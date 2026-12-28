import fs from "node:fs";
import path from "node:path";
import express from "express";
import type { Pool } from "pg";
import type { Redis } from "ioredis";
import pino from "pino";
import { pinoHttp } from "pino-http";
import { adminAuth } from "./middleware/admin-auth";
import { errorHandler, notFoundHandler } from "./errors";
import { apiRouter } from "./routes";

type AppDeps = {
  pool: Pool;
  redis: Redis;
  adminApiKey: string;
  channel: string;
  logLevel: string;
};

export function createApp(deps: AppDeps) {
  const app = express();
  const log = pino({ level: deps.logLevel });

  app.disable("x-powered-by");
  app.use(express.json({ limit: "1mb" }));
  app.use(
    pinoHttp({
      logger: log,
      autoLogging: {
        ignore: (req) => req.url === "/healthz" || req.url === "/readyz" || req.url === "/openapi.yaml",
      },
    }),
  );

  app.get("/healthz", (_req, res) => {
    res.json({ status: "ok" });
  });

  app.get("/readyz", async (_req, res) => {
    try {
      await deps.pool.query("SELECT 1");
      const pong = await deps.redis.ping();
      if (pong !== "PONG") {
        throw new Error("redis ping failed");
      }
      res.json({ status: "ready" });
    } catch {
      res.status(503).json({ status: "not ready" });
    }
  });

  app.get("/openapi.yaml", (_req, res) => {
    const specPath = findOpenApiPath();
    res.type("text/yaml").send(fs.readFileSync(specPath, "utf8"));
  });

  app.get("/docs", (_req, res) => {
    res.type("html").send(`<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <title>Rate Limiter Control Plane REST API</title>
    <style>
      body { font-family: sans-serif; max-width: 720px; margin: 40px auto; line-height: 1.5; }
      code { background: #f4f4f4; padding: 2px 4px; }
    </style>
  </head>
  <body>
    <h1>Control Plane REST API</h1>
    <p>This service is a versioned REST API under <code>/v1</code>.</p>
    <p>OpenAPI spec: <a href="/openapi.yaml"><code>/openapi.yaml</code></a></p>
    <p>Authenticate with <code>X-Admin-Key</code> or <code>Authorization: Bearer</code>.</p>
  </body>
</html>`);
  });

  app.use("/v1", adminAuth(deps.adminApiKey), apiRouter({ pool: deps.pool, redis: deps.redis, channel: deps.channel }));
  app.use(notFoundHandler);
  app.use(errorHandler);
  return app;
}

function findOpenApiPath(): string {
  const candidates = [
    path.join(__dirname, "..", "openapi.yaml"),
    path.join(__dirname, "..", "..", "openapi.yaml"),
    path.join(process.cwd(), "openapi.yaml"),
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  throw new Error("openapi.yaml not found");
}
