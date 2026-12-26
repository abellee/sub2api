-- A successful admission is the only event that can increase concurrency.
-- Track the lowest pre-admission count in each second of the fast window.
-- A newer lower count supersedes older higher ones. Counting net growth
-- prevents repeated releases and replacements from looking like a surge.
local function detectGrowth(key, lows, now, before, fast, threshold)
    redis.call('ZREMRANGEBYSCORE', lows, before, '+inf')
    redis.call('ZADD', lows, 'NX', before, now)
    local low = redis.call('ZRANGE', lows, 0, 0, 'WITHSCORES')
    while tonumber(low[1]) <= now - fast do
        redis.call('ZREM', lows, low[1])
        low = redis.call('ZRANGE', lows, 0, 0, 'WITHSCORES')
    end
    if before + 1 - tonumber(low[2]) >= threshold then
        redis.call('ZADD', key, -now, 'fast')
        -- Require a fresh increase to extend fast mode.
        redis.call('DEL', lows)
    else
        redis.call('EXPIRE', lows, fast)
    end
end

-- Scores are observed concurrency, members are Redis seconds. A newer
-- equal/higher sample supersedes all lower samples. Each second keeps one peak.
-- The active marker tracks the first request or last observation at or
-- above the threshold. Low traffic keeps the key alive but never restarts
-- the 10-minute timer. Read-only polling does neither.
local function observe(key, now, count, minimum, normal)
    if count >= math.max(1, minimum - 5) then
        redis.call('ZADD', key, -now, 'active')
    else
        redis.call('ZADD', key, 'NX', -now, 'active')
    end
    redis.call('EXPIRE', key, 600)
    redis.call('ZREMRANGEBYSCORE', key, 1, count)
    if not redis.call('ZSCORE', key, now) then
        redis.call('ZADD', key, count, now)
        -- The oldest peak is the highest. Even a release-only sequence
        -- needs at most one sample per second plus the two timers.
        redis.call('ZREMRANGEBYRANK', key, normal + 2, -1)
    end
end

local function capacity(key, now, count, minimum, maximum, normal, fast)
    local trigger = -tonumber(redis.call('ZSCORE', key, 'fast') or 0)
    local window = now - trigger < fast and fast or normal
    -- When widening again, do not bring back peaks already aged out during
    -- the fast window, even if nobody read the limit during that time.
    local cutoff = now - window
    if window == normal then cutoff = math.max(cutoff, trigger - 1) end
    if count < math.max(1, minimum - 5) then
        local last = redis.call('ZSCORE', key, 'active')
        if not last or -tonumber(last) <= now - 600 then return minimum, window end
    end
    while true do
        local top = redis.call('ZREVRANGE', key, 0, 0, 'WITHSCORES')
        if not top[1] or tonumber(top[2]) <= 0 then break end
        if tonumber(top[1]) > cutoff then
            count = math.max(count, tonumber(top[2]))
            break
        end
        redis.call('ZREM', key, top[1])
    end
    return math.min(maximum, math.max(minimum, count + 50)), window
end
