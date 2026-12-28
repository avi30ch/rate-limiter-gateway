export type Config = {
  port: number;
  databaseUrl: string;
  redisUrl: string;
  adminApiKey: string;
  policyChannel: string;
  seedDemo: boolean;
  demoApiKey: string;
  demoUpstreamUrl: string;
  logLevel: string;
};

export function loadConfig(): Config {
  const adminApiKey = process.env.ADMIN_API_KEY ?? "";
  if (!adminApiKey) {
    throw new Error("ADMIN_API_KEY is required");
  }

  return {
    port: Number(process.env.PORT ?? 8090),
    databaseUrl: process.env.DATABASE_URL ?? "postgres://ratelimit:ratelimit@localhost:5432/ratelimit",
    redisUrl: process.env.REDIS_URL ?? "redis://localhost:6379",
    adminApiKey,
    policyChannel: process.env.POLICY_CHANNEL ?? "rl:policy-updates",
    seedDemo: (process.env.SEED_DEMO ?? "false").toLowerCase() === "true",
    demoApiKey: process.env.DEMO_API_KEY ?? "demo-api-key",
    demoUpstreamUrl: process.env.DEMO_UPSTREAM_URL ?? "http://localhost:8081",
    logLevel: process.env.LOG_LEVEL ?? "info",
  };
}
