import http from "k6/http";

export const options = {
  vus: Number(__ENV.VUS || 40),
  duration: __ENV.DURATION || "15s",
};

const UPSTREAM_URL = __ENV.UPSTREAM_URL || "http://localhost:8081";

export default function () {
  http.get(`${UPSTREAM_URL}/bench`);
}
