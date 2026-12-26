-- Scores are observed concurrency, members are Redis seconds. A newer
-- equal/higher sample supersedes all lower samples. Each second keeps one peak.
-- The negative score tracks the first request or last observation at or
-- above the threshold. Low traffic keeps the key alive but never restarts
-- the 10-minute timer. Read-only polling does neither.
local function observe(key, now, count, minimum)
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
        -- needs at most 30 distinct seconds plus the timer.
        redis.call('ZREMRANGEBYRANK', key, 31, -1)
    end
end

local function capacity(key, now, count, minimum, maximum)
    if count < math.max(1, minimum - 5) then
        local last = redis.call('ZSCORE', key, 'active')
        if not last or -tonumber(last) <= now - 600 then return minimum end
    end
    while true do
        local top = redis.call('ZREVRANGE', key, 0, 0, 'WITHSCORES')
        if not top[1] or top[1] == 'active' then break end
        if tonumber(top[1]) > now - 30 then
            count = math.max(count, tonumber(top[2]))
            break
        end
        redis.call('ZREM', key, top[1])
    end
    return math.min(maximum, math.max(minimum, count + 50))
end
