import type { Redis } from "ioredis";
import type { Pool } from "pg";
import { query } from "./db";

export type PolicyRow = {
  tenant_id: string;
  name: string;
  upstream_url: string;
  enabled: boolean;
  algorithm: string;
  limit_count: number;
  window_seconds: number;
  burst: number;
  refill_rate: number;
};

export type KeyRow = {
  id: string;
  tenant_id: string;
  key_hash: string;
  status: string;
};

const apiKeyKey = (hash: string) => `rl:apikey:${hash}`;
const policyKey = (tenantId: string) => `rl:tenant:${tenantId}:policy`;

export async function publishUpdate(
  redis: Redis,
  channel: string,
  payload: { type: string; tenant_id?: string },
): Promise<void> {
  await redis.publish(channel, JSON.stringify(payload));
}

export async function writeKey(redis: Redis, key: KeyRow): Promise<void> {
  if (key.status !== "active") {
    await redis.del(apiKeyKey(key.key_hash));
    return;
  }
  await redis.set(
    apiKeyKey(key.key_hash),
    JSON.stringify({
      tenant_id: key.tenant_id,
      key_id: key.id,
      status: key.status,
    }),
  );
}

export async function writePolicy(redis: Redis, policy: PolicyRow): Promise<void> {
  await redis.set(
    policyKey(policy.tenant_id),
    JSON.stringify({
      tenant_id: policy.tenant_id,
      name: policy.name,
      algorithm: policy.algorithm,
      limit: policy.limit_count,
      window_seconds: policy.window_seconds,
      burst: policy.burst,
      refill_rate: Number(policy.refill_rate),
      upstream_url: policy.upstream_url,
      enabled: policy.enabled,
    }),
  );
}

export async function deleteTenantState(redis: Redis, tenantId: string, hashes: string[]): Promise<void> {
  const keys = [policyKey(tenantId), ...hashes.map(apiKeyKey)];
  if (keys.length > 0) {
    await redis.del(...keys);
  }
}

// Rebuild Redis from Postgres so a flushed cache does not take the gateway down.
export async function hydrateRedis(pool: Pool, redis: Redis): Promise<void> {
  const policies = await query<PolicyRow>(
    pool,
    `SELECT t.id AS tenant_id, t.name, t.upstream_url, t.enabled,
            p.algorithm, p.limit_count, p.window_seconds, p.burst, p.refill_rate
       FROM tenants t
       JOIN policies p ON p.tenant_id = t.id`,
  );
  const keys = await query<KeyRow>(pool, `SELECT id, tenant_id, key_hash, status FROM api_keys`);

  const pipeline = redis.pipeline();
  for (const policy of policies) {
    pipeline.set(
      policyKey(policy.tenant_id),
      JSON.stringify({
        tenant_id: policy.tenant_id,
        name: policy.name,
        algorithm: policy.algorithm,
        limit: policy.limit_count,
        window_seconds: policy.window_seconds,
        burst: policy.burst,
        refill_rate: Number(policy.refill_rate),
        upstream_url: policy.upstream_url,
        enabled: policy.enabled,
      }),
    );
  }
  for (const key of keys) {
    if (key.status === "active") {
      pipeline.set(
        apiKeyKey(key.key_hash),
        JSON.stringify({ tenant_id: key.tenant_id, key_id: key.id, status: key.status }),
      );
    } else {
      pipeline.del(apiKeyKey(key.key_hash));
    }
  }
  await pipeline.exec();
}

export async function readUsage(redis: Redis, tenantId: string) {
  const [requests, allowed, limited] = await redis.mget(
    `rl:metrics:${tenantId}:requests`,
    `rl:metrics:${tenantId}:allowed`,
    `rl:metrics:${tenantId}:limited`,
  );
  return {
    tenant_id: tenantId,
    requests: Number(requests ?? 0),
    allowed: Number(allowed ?? 0),
    limited: Number(limited ?? 0),
  };
}
