-- Atomic token bucket. Redis TIME keeps clocks consistent across gateway replicas.
-- KEYS[1] bucket hash key
-- ARGV[1] refill rate (tokens per second)
-- ARGV[2] burst (bucket capacity)
-- ARGV[3] tokens requested (usually 1)
--
-- Returns: {allowed, remaining, retry_after_seconds, reset_unix, limit}

local key = KEYS[1]
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local requested = tonumber(ARGV[3])

local t = redis.call('TIME')
local now_ms = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)

local data = redis.call('HMGET', key, 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])

if tokens == nil or ts == nil then
  tokens = burst
  ts = now_ms
end

local elapsed_ms = now_ms - ts
if elapsed_ms < 0 then
  elapsed_ms = 0
end

tokens = math.min(burst, tokens + (elapsed_ms / 1000.0) * rate)

local allowed = 0
local retry_after = 0

if tokens >= requested then
  allowed = 1
  tokens = tokens - requested
else
  local deficit = requested - tokens
  if rate > 0 then
    retry_after = math.ceil(deficit / rate)
  else
    retry_after = 1
  end
  if retry_after < 1 then
    retry_after = 1
  end
end

redis.call('HSET', key, 'tokens', tokens, 'ts', now_ms)

-- Keep the key around long enough to refill from empty, plus a little slack.
local ttl_ms = 60000
if rate > 0 then
  ttl_ms = math.ceil((burst / rate) * 1000) + 5000
end
redis.call('PEXPIRE', key, ttl_ms)

local remaining = math.floor(tokens)
if remaining < 0 then
  remaining = 0
end

-- Seconds until the bucket is full again. Useful as X-RateLimit-Reset.
local reset_unix = tonumber(t[1])
if rate > 0 and tokens < burst then
  reset_unix = reset_unix + math.ceil((burst - tokens) / rate)
end

return {allowed, remaining, retry_after, reset_unix, math.floor(burst)}
