import { loadConfig } from "./config";
import { createPool, migrate } from "./db";
import { createApp } from "./app";
import Redis from "ioredis";
import pino from "pino";
import { hydrateRedis } from "./redis-sync";
import { seedDemoTenant } from "./seed";

async function main() {
  const cfg = loadConfig();
  const log = pino({ level: cfg.logLevel });
  const pool = createPool(cfg.databaseUrl);
  const redis = new Redis(cfg.redisUrl);

  await migrate(pool);
  await hydrateRedis(pool, redis);

  if (cfg.seedDemo) {
    await seedDemoTenant(
      pool,
      redis,
      { demoApiKey: cfg.demoApiKey, demoUpstreamUrl: cfg.demoUpstreamUrl },
      log,
    );
  }

  const app = createApp({
    pool,
    redis,
    adminApiKey: cfg.adminApiKey,
    channel: cfg.policyChannel,
    logLevel: cfg.logLevel,
  });

  const server = app.listen(cfg.port, () => {
    log.info({ port: cfg.port }, "control plane listening");
  });

  const shutdown = async (signal: string) => {
    log.info({ signal }, "shutting down");
    server.close();
    await redis.quit();
    await pool.end();
    process.exit(0);
  };

  process.on("SIGINT", () => void shutdown("SIGINT"));
  process.on("SIGTERM", () => void shutdown("SIGTERM"));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
