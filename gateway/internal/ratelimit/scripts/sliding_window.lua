-- Sliding-window counter: weighted blend of the previous and current fixed windows.
-- Cheaper than a request log, and smoother than a plain fixed window.
-- KEYS[1] key prefix for this tenant (window id is appended)
-- ARGV[1] max requests per window
-- ARGV[2] window size in milliseconds
--
-- Returns: {allowed, remaining, retry_after_seconds, reset_unix, limit}

local prefix = KEYS[1]
local limit = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])

local t = redis.call('TIME')
local now_ms = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)

local window_id = math.floor(now_ms / window_ms)
local elapsed = now_ms % window_ms

local curr_key = prefix .. ':' .. tostring(window_id)
local prev_key = prefix .. ':' .. tostring(window_id - 1)

local curr = tonumber(redis.call('GET', curr_key) or '0')
local prev = tonumber(redis.call('GET', prev_key) or '0')

local weight = (window_ms - elapsed) / window_ms
local estimate = (prev * weight) + curr

local allowed = 0
local remaining = 0
local retry_after = 0

if estimate + 1 <= limit then
  allowed = 1
  curr = tonumber(redis.call('INCR', curr_key))
  redis.call('PEXPIRE', curr_key, window_ms * 2)
  estimate = (prev * weight) + curr
  remaining = math.floor(limit - estimate)
  if remaining < 0 then
    remaining = 0
  end
else
  remaining = 0
  -- Wait until the current window rolls. Not perfect, but clients can retry then.
  local wait_ms = window_ms - elapsed
  if wait_ms < 1 then
    wait_ms = 1
  end
  retry_after = math.ceil(wait_ms / 1000)
  if retry_after < 1 then
    retry_after = 1
  end
end

local reset_unix = math.floor(((window_id + 1) * window_ms) / 1000)

return {allowed, remaining, retry_after, reset_unix, limit}
