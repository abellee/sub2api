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
local function observe(key, starts, now, before, count, minimum, normal)
    if count >= math.max(1, minimum - 5) then
        redis.call('ZADD', key, -now, 'active')
    else
        redis.call('ZADD', key, 'NX', -now, 'active')
    end
    redis.call('EXPIRE', key, 600)
    -- Save the count before the first change each second. Unlike the
    -- fast-mode trigger, this history survives each threshold crossing.
    local high = redis.call('ZSCORE', key, now)
    if not high then
        redis.call('ZREMRANGEBYSCORE', starts, '-inf', now - normal)
        redis.call('ZADD', starts, now, now .. ':' .. before)
        redis.call('EXPIRE', starts, normal)
    end
    if not high or count > tonumber(high) then
        redis.call('ZREMRANGEBYSCORE', key, 1, count)
        redis.call('ZADD', key, count, now)
        -- The oldest peak is the highest. Even a release-only sequence
        -- needs at most one sample per second plus the two timers.
        redis.call('ZREMRANGEBYRANK', key, normal + 2, -1)
    end
end

local function netGrowth(starts, cutoff, current)
    local first = redis.call('ZRANGEBYSCORE', starts, cutoff + 1, '+inf', 'LIMIT', 0, 1)[1]
    if not first then return 0 end
    return math.max(0, current - tonumber(string.match(first, ':(%d+)$')))
end

-- Project one window ahead: 1/3 full-window rate, 2/3 recent rate,
-- plus 50% headroom. Net growth excludes turnover and rejected requests.
local function increment(starts, now, current, window, cutoff, lower, upper)
    if current == 0 or lower == upper then return lower end
    local recent = math.ceil(window / 2)
    local total = netGrowth(starts, cutoff, current)
    local latest = netGrowth(starts, math.max(cutoff, now - recent), current)
    local forecast = math.ceil(total / 2 + latest * window / recent)
    return math.max(lower, math.min(upper, forecast))
end

local function capacity(key, starts, now, count, minimum, maximum, normal, fast, lower, upper)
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
    -- On return to normal, keep the trigger peak but do not project that
    -- same burst into the longer window a second time.
    local growthCutoff = window == normal and math.max(cutoff, trigger) or cutoff
    local extra = increment(starts, now, count, window, growthCutoff, lower, upper)
    while true do
        local top = redis.call('ZREVRANGE', key, 0, 0, 'WITHSCORES')
        if not top[1] or tonumber(top[2]) <= 0 then break end
        if tonumber(top[1]) > cutoff then
            count = math.max(count, tonumber(top[2]))
            break
        end
        redis.call('ZREM', key, top[1])
    end
    return math.min(maximum, math.max(minimum, count + extra)), window
end
