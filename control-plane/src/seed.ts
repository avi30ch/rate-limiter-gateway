import type { Pool } from "pg";
import type { Redis } from "ioredis";
import type { Logger } from "pino";
import { hashApiKey } from "./hash";
import { query } from "./db";
import { hydrateRedis } from "./redis-sync";

export async function seedDemoTenant(
  pool: Pool,
  redis: Redis,
  opts: { demoApiKey: string; demoUpstreamUrl: string },
  log: Logger,
): Promise<void> {
  const existing = await query<{ id: string }>(pool, "SELECT id FROM tenants WHERE name = $1", ["demo"]);
  if (existing.length > 0) {
    await hydrateRedis(pool, redis);
    log.info("demo tenant already present, redis rehydrated");
    return;
  }

  const tenants = await query<{ id: string }>(
    pool,
    `INSERT INTO tenants (name, upstream_url, enabled)
     VALUES ($1, $2, TRUE)
     RETURNING id`,
    ["demo", opts.demoUpstreamUrl],
  );
  const tenantId = tenants[0].id;

  await pool.query(
    `INSERT INTO policies (tenant_id, algorithm, limit_count, window_seconds, burst, refill_rate)
     VALUES ($1, 'token_bucket', 100, 60, 20, 10)`,
    [tenantId],
  );

  const hash = hashApiKey(opts.demoApiKey);
  await pool.query(
    `INSERT INTO api_keys (tenant_id, name, key_hash, key_prefix, status)
     VALUES ($1, 'demo', $2, $3, 'active')`,
    [tenantId, hash, opts.demoApiKey.slice(0, 12)],
  );

  await hydrateRedis(pool, redis);
  log.info({ tenantId }, "seeded demo tenant");
}
