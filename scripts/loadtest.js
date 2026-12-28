import http from "k6/http";
import { check } from "k6";
import { Rate } from "k6/metrics";

const errors = new Rate("errors");

export const options = {
  vus: Number(__ENV.VUS || 40),
  duration: __ENV.DURATION || "20s",
};

const GATEWAY_URL = __ENV.GATEWAY_URL || "http://localhost:8080";
const API_KEY = __ENV.API_KEY || "demo-api-key";

export default function () {
  const res = http.get(`${GATEWAY_URL}/bench`, {
    headers: { "X-API-Key": API_KEY },
  });
  const ok = check(res, {
    "status is 200": (r) => r.status === 200,
  });
  errors.add(!ok);
}
