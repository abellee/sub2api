-- One account's admission and outcome are serialized with its group routing state.
-- KEYS: routing hash, account metadata, attempts, errors, active leases, stage results, history, recovery concurrency, monitored members
local routes,meta,total,errors,active,results,history,recovering,members=unpack(KEYS)
local groupTotal,groupErrors=KEYS[10],KEYS[11]
local op,id,token,outcome=ARGV[1],ARGV[2],ARGV[3],ARGV[4]
-- A follower may still be using the previous policy while a stop propagates.
if redis.call('SISMEMBER',members,id)==0 then
    if op=='read' then return '{}' end
    return 2
end
local p=cjson.decode(ARGV[5])
local now=tonumber(ARGV[6])
local function get(k) return tonumber(redis.call('HGET',meta,k)) or 0 end
local stage,untilAt,nextTrial=get('stage'),get('until'),get('next')
local function route()
    if stage==0 then redis.call('HDEL',routes,id)
    else redis.call('HSET',routes,id,cjson.encode({stage,untilAt,nextTrial})) end
end
local function log(reason)
    redis.call('LPUSH',history,now..' '..reason)
    redis.call('LTRIM',history,0,19)
    redis.call('EXPIRE',history,604800)
end
local function change(value,why)
    stage=value
    untilAt=stage==-1 and now+p.CooldownSeconds or 0
    nextTrial=0
    redis.call('HSET',meta,'stage',stage,'until',untilAt,'next',0,'streak',0,'wins',0,'successes',0)
    redis.call('DEL',results,active)
    if stage<=0 then redis.call('DEL',recovering) end
    if value~=-1 then redis.call('DEL',total,errors) end
    if value==0 then redis.call('EXPIRE',meta,p.WindowSeconds) end
    route()
    log(why)
end
if op=='reset' then change(0,'手动解除报错限制') return 1 end
if stage>0 and not p.Gradual then change(0,'已关闭分阶段恢复') end
if stage==-1 and now>=untilAt then
    if p.Gradual then change(1,'冷却结束，进入阶段 1') else change(0,'冷却结束，恢复正常') end
end
-- A derived group only shares the source's cooldown and recovery leases.
if op=='inherit' and stage==0 then return 2 end
if op=='start' or op=='inherit' then
    redis.call('ZREMRANGEBYSCORE',active,'-inf',now)
    local cap=tonumber(ARGV[7])
    local temporary=ARGV[8]=='temporary'
    if stage==-1 and not temporary then
        if ARGV[8]~='last' then return -1 end
        cap=1
    elseif stage>0 and not temporary then
        if stage==1 then cap=p.FirstConcurrency
        else cap=math.max(p.FirstConcurrency,math.floor(cap*p.Steps[stage-1].ConcurrencyPercent/100)) end
    end
    if stage~=0 and not temporary then
        local original=tonumber(ARGV[7])
        if original>0 then cap=math.min(cap,original) end
        redis.call('ZREMRANGEBYSCORE',recovering,'-inf',now)
        if redis.call('ZCARD',recovering)>=cap then return 0 end
        redis.call('ZADD',recovering,now+86400,token)
        redis.call('EXPIRE',recovering,86400)
    end
    if stage>0 then
        nextTrial=now+p.TrialSeconds
        redis.call('HSET',meta,'next',nextTrial)
        route()
    end
    redis.call('ZADD',active,now+86400,token)
    redis.call('EXPIRE',active,86400)
    return 1
end
if op=='finish' then
    -- A stage change invalidates old leases. Duplicate callbacks are also ignored.
    local limited=redis.call('ZREM',recovering,token)
    if redis.call('ZREM',active,token)==0 or outcome=='' or (stage==-1 and limited==1) then return 0 end
end
local cutoff=now-p.WindowSeconds
redis.call('ZREMRANGEBYSCORE',total,'-inf',cutoff)
redis.call('ZREMRANGEBYSCORE',errors,'-inf',cutoff)
-- The group window survives individual cooldowns and stage changes.
-- Only accepted, classified completions reach this point.
local gated=(p.GroupMaxPercent or 0)>0
local gn,gf
if gated then
    redis.call('ZREMRANGEBYSCORE',groupTotal,'-inf',cutoff)
    redis.call('ZREMRANGEBYSCORE',groupErrors,'-inf',cutoff)
    if op=='finish' then
        local attempt=id..':'..token
        redis.call('ZADD',groupTotal,now,attempt)
        redis.call('EXPIRE',groupTotal,p.WindowSeconds)
        if outcome~='ok' then
            redis.call('ZADD',groupErrors,now,attempt)
            redis.call('EXPIRE',groupErrors,p.WindowSeconds)
        end
    end
    gn,gf=redis.call('ZCARD',groupTotal),redis.call('ZCARD',groupErrors)
end
if op=='read' then
    local events=redis.call('LRANGE',history,0,19)
    return cjson.encode({GroupTotal=gn,GroupFailed=gf,Stage=stage,Last=ARGV[8]=='last',Until=untilAt,Next=nextTrial,Total=redis.call('ZCARD',total),Failed=redis.call('ZCARD',errors),
        Samples=redis.call('LLEN',results),Wins=get('wins'),History=#events>0 and events or nil})
end
local ok=outcome=='ok'
local streak=0
redis.call('ZADD',total,now,token)
redis.call('EXPIRE',total,p.WindowSeconds)
if not ok then
    redis.call('ZADD',errors,now,token)
    redis.call('EXPIRE',errors,p.WindowSeconds)
    streak=math.min(get('streak')+1,redis.call('ZCARD',errors))
    log(outcome)
end
redis.call('HSET',meta,'streak',streak)
-- Temporary traffic is measured even during cooldown. Keep the original deadline.
if stage==-1 then return 1 end
if stage==0 then redis.call('EXPIRE',meta,p.WindowSeconds) else redis.call('PERSIST',meta) end
local n,f=redis.call('ZCARD',total),redis.call('ZCARD',errors)
local within=gated and gf*100<=p.GroupMaxPercent*gn
local impact=not gated or (not within and f*gn>=gf*n)
local reason=nil
if not ok then
    if stage==1 then reason='试运行失败'
    elseif streak>=p.Consecutive then reason='连续报错 '..streak..' 次'
    elseif n>=p.MinSamples and f*100>=p.ErrorPercent*n then reason='报错 '..f..'/'..n end
end
if reason and impact then
    if gated then reason=reason..'，全组报错 '..gf..'/'..gn end
    change(-1,reason..'，暂停调度')
    redis.call('PERSIST',meta)
    return 1
end
if stage==0 then return 1 end
local successes=0
if gated then
    if ok then successes=get('successes')+1 end
    redis.call('HSET',meta,'successes',successes)
    if not ok and stage==1 then
        redis.call('DEL',results)
        redis.call('HSET',meta,'wins',0)
        return 1
    end
    if ok then
        -- Prefer the next real request as soon as this one has succeeded.
        nextTrial=0
        redis.call('HSET',meta,'next',0)
        route()
    end
end
local step=p.Steps[stage-1]
local needed=stage==1 and p.FirstSuccesses or step.Samples
local wins=get('wins')+(ok and 1 or 0)
local size=redis.call('RPUSH',results,ok and '1' or '0')
while size>needed do
    wins=wins-tonumber(redis.call('LPOP',results))
    size=size-1
end
redis.call('HSET',meta,'wins',wins)
if within and successes>=p.FirstSuccesses then
    change(0,'全组报错率达标，连续成功，已恢复正常调度')
elseif impact and stage>1 and size>=p.BackoffSamples and wins*100<size*p.BackoffPercent then
    change(stage-1,'成功率过低，退回阶段 '..(stage-1))
elseif size>=needed and (stage==1 or wins*100>=size*step.SuccessPercent) then
    if stage==4 then change(0,'恢复正常调度') else change(stage+1,'进入阶段 '..(stage+1)) end
end
return 1
