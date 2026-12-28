import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import request from "supertest";
import Redis from "ioredis";
import { createPool, migrate } from "../src/db";
import { createApp } from "../src/app";
import { hashApiKey } from "../src/hash";
import type { Pool } from "pg";

const databaseUrl =
  process.env.DATABASE_URL ?? "postgres://ratelimit:ratelimit@127.0.0.1:5432/ratelimit_test";
const redisUrl = process.env.REDIS_URL ?? "redis://localhost:6379";
const adminKey = "test-admin-key";

let pool: Pool;
let redis: Redis;
let app: ReturnType<typeof createApp>;

beforeAll(async () => {
  pool = createPool(databaseUrl);
  redis = new Redis(redisUrl);
  await migrate(pool);
  app = createApp({
    pool,
    redis,
    adminApiKey: adminKey,
    channel: "rl:policy-updates",
    logLevel: "silent",
  });
});

beforeEach(async () => {
  await pool.query("TRUNCATE api_keys, policies, tenants CASCADE");
  const keys = await redis.keys("rl:*");
  if (keys.length > 0) {
    await redis.del(...keys);
  }
});

afterAll(async () => {
  await redis.quit();
  await pool.end();
});

function admin() {
  return { "X-Admin-Key": adminKey };
}

describe("control plane REST API", () => {
  it("rejects unauthenticated requests with a consistent error envelope", async () => {
    const res = await request(app).get("/v1/tenants");
    expect(res.status).toBe(401);
    expect(res.body.error.code).toBe("unauthorized");
  });

  it("serves the OpenAPI spec", async () => {
    const res = await request(app).get("/openapi.yaml");
    expect(res.status).toBe(200);
    expect(res.text).toContain("Rate Limiter Control Plane REST API");
    expect(res.text).toContain("/v1/tenants/{tenantId}/api-keys");
  });

  it("creates a tenant with a default policy and syncs Redis", async () => {
    const res = await request(app)
      .post("/v1/tenants")
      .set(admin())
      .send({ name: "acme", upstream_url: "http://echo:8081" });

    expect(res.status).toBe(201);
    expect(res.headers.location).toBe(`/v1/tenants/${res.body.data.id}`);
    expect(res.body.data.name).toBe("acme");

    const cached = await redis.get(`rl:tenant:${res.body.data.id}:policy`);
    expect(cached).toBeTruthy();
    const policy = JSON.parse(cached!);
    expect(policy.algorithm).toBe("token_bucket");
    expect(policy.upstream_url).toBe("http://echo:8081");
  });

  it("paginates tenant listing", async () => {
    for (const name of ["one", "two", "three"]) {
      await request(app).post("/v1/tenants").set(admin()).send({ name, upstream_url: "http://echo:8081" });
    }

    const first = await request(app).get("/v1/tenants?limit=2").set(admin());
    expect(first.status).toBe(200);
    expect(first.body.data).toHaveLength(2);
    expect(first.body.pagination.next_cursor).toBeTruthy();

    const second = await request(app)
      .get(`/v1/tenants?limit=2&cursor=${encodeURIComponent(first.body.pagination.next_cursor)}`)
      .set(admin());
    expect(second.body.data).toHaveLength(1);
    expect(second.body.pagination.next_cursor).toBeNull();
  });

  it("creates, rotates, and revokes API keys without storing plaintext", async () => {
    const tenant = await request(app)
      .post("/v1/tenants")
      .set(admin())
      .send({ name: "keys-co", upstream_url: "http://echo:8081" });
    const tenantId = tenant.body.data.id;

    const created = await request(app)
      .post(`/v1/tenants/${tenantId}/api-keys`)
      .set(admin())
      .send({ name: "primary" });
    expect(created.status).toBe(201);
    expect(created.body.data.secret).toMatch(/^rlk_/);

    const hash = hashApiKey(created.body.data.secret);
    const stored = await pool.query("SELECT key_hash FROM api_keys WHERE id = $1", [created.body.data.id]);
    expect(stored.rows[0].key_hash).toBe(hash);
    expect(stored.rows[0].key_hash).not.toBe(created.body.data.secret);

    const listed = await request(app).get(`/v1/tenants/${tenantId}/api-keys`).set(admin());
    expect(listed.body.data[0].secret).toBeUndefined();

    const rotated = await request(app)
      .post(`/v1/tenants/${tenantId}/api-keys/${created.body.data.id}/rotate`)
      .set(admin());
    expect(rotated.status).toBe(201);
    expect(rotated.body.data.secret).not.toBe(created.body.data.secret);

    const oldRedis = await redis.get(`rl:apikey:${hash}`);
    expect(oldRedis).toBeNull();

    const revoked = await request(app)
      .delete(`/v1/tenants/${tenantId}/api-keys/${rotated.body.data.id}`)
      .set(admin());
    expect(revoked.status).toBe(200);
    expect(revoked.body.data.status).toBe("revoked");
    const newHash = hashApiKey(rotated.body.data.secret);
    expect(await redis.get(`rl:apikey:${newHash}`)).toBeNull();
  });

  it("replaces a policy through /v1/policies and publishes the change", async () => {
    const tenant = await request(app)
      .post("/v1/tenants")
      .set(admin())
      .send({ name: "policy-co", upstream_url: "http://echo:8081" });
    const tenantId = tenant.body.data.id;

    const updated = await request(app).put(`/v1/policies/${tenantId}`).set(admin()).send({
      algorithm: "sliding_window",
      limit: 50,
      window_seconds: 30,
      burst: 50,
      refill_rate: 2,
    });
    expect(updated.status).toBe(200);
    expect(updated.body.data.algorithm).toBe("sliding_window");

    const cached = JSON.parse((await redis.get(`rl:tenant:${tenantId}:policy`))!);
    expect(cached.algorithm).toBe("sliding_window");
    expect(cached.limit).toBe(50);

    const listed = await request(app).get("/v1/policies").set(admin());
    expect(listed.body.data[0].tenant_id).toBe(tenantId);
  });

  it("returns live usage metrics for a tenant", async () => {
    const tenant = await request(app)
      .post("/v1/tenants")
      .set(admin())
      .send({ name: "metrics-co", upstream_url: "http://echo:8081" });
    const tenantId = tenant.body.data.id;

    await redis.set(`rl:metrics:${tenantId}:requests`, 9);
    await redis.set(`rl:metrics:${tenantId}:allowed`, 7);
    await redis.set(`rl:metrics:${tenantId}:limited`, 2);

    const res = await request(app).get(`/v1/tenants/${tenantId}/metrics`).set(admin());
    expect(res.status).toBe(200);
    expect(res.body.data).toEqual({
      tenant_id: tenantId,
      requests: 9,
      allowed: 7,
      limited: 2,
    });
  });
});
