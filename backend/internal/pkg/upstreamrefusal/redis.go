package upstreamrefusal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
)

const (
	redisPrefix    = "upstream-refusal:{v1}:"
	configKey      = redisPrefix + "config"
	configChannel  = redisPrefix + "config-changed"
	activeKey      = redisPrefix + "active"
	readTimeout    = 150 * time.Millisecond
	writeTimeout   = 500 * time.Millisecond
	eventRetention = 2 * time.Minute
)

var (
	ErrConflict   = errors.New("upstream refusal cooldown configuration changed")
	ErrInvalidKey = errors.New("invalid upstream refusal cooldown ID")
)

type redisStore struct {
	read, write *redis.Client
}

func newRedisStore(shared *redis.Client) *redisStore {
	opts := *shared.Options()
	opts.ContextTimeoutEnabled = true
	opts.MaxRetries = -1
	opts.MinIdleConns = 0
	opts.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout, opts.PoolTimeout = readTimeout, readTimeout, readTimeout, readTimeout
	read := redis.NewClient(&opts)
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout, opts.PoolTimeout = writeTimeout, writeTimeout, writeTimeout, writeTimeout
	return &redisStore{read: read, write: redis.NewClient(&opts)}
}

type sampledRedisClock struct {
	millis   int64
	received time.Time
}

// Use the time the Redis reply arrived as the monotonic origin. The resulting
// timestamp is a conservative lower bound while Redis time advances normally.
func (c sampledRedisClock) eventTime() time.Time {
	return time.UnixMilli(c.millis + time.Since(c.received).Milliseconds())
}

var loadConfigScript = redis.NewScript(redisTime + `
return {redis.call('GET', KEYS[1]) or '', now}
`)

func (s *redisStore) load(ctx context.Context, client *redis.Client) (Config, sampledRedisClock, error) {
	result, err := loadConfigScript.Run(ctx, client, []string{configKey}).Slice()
	if err != nil {
		return Config{}, sampledRedisClock{}, err
	}
	if len(result) != 2 {
		return Config{}, sampledRedisClock{}, fmt.Errorf("invalid refusal configuration reply")
	}
	data, configOK := result[0].(string)
	millis, clockOK := result[1].(int64)
	if !configOK || !clockOK {
		return Config{}, sampledRedisClock{}, fmt.Errorf("invalid refusal configuration reply")
	}
	clock := sampledRedisClock{millis: millis, received: time.Now()}
	if data == "" {
		return DefaultConfig(), clock, nil
	}
	var config Config
	if err := json.Unmarshal([]byte(data), &config); err != nil {
		return Config{}, sampledRedisClock{}, err
	}
	if err := config.Validate(); err != nil {
		return Config{}, sampledRedisClock{}, err
	}
	return config.normalized(), clock, nil
}

var saveConfigScript = redis.NewScript(redisTime + `
local previous = redis.call('GET', KEYS[1])
local current = previous and cjson.decode(previous).version or ''
if current ~= ARGV[1] then return 0 end
redis.call('SET', KEYS[1], ARGV[2])
redis.pcall('PUBLISH', KEYS[2], ARGV[3])
return now
`)

func (s *redisStore) save(ctx context.Context, previous string, config Config) (sampledRedisClock, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return sampledRedisClock{}, err
	}
	written, err := saveConfigScript.Run(ctx, s.write, []string{configKey, configChannel}, previous, raw, config.Version).Int64()
	if err == nil && written == 0 {
		return sampledRedisClock{}, ErrConflict
	}
	return sampledRedisClock{millis: written, received: time.Now()}, err
}

type ActiveRecord struct {
	ID           string `json:"id"`
	UserID       int64  `json:"user_id"`
	Scope        string `json:"scope"`
	TargetID     int64  `json:"target_id"`
	UntilMS      int64  `json:"until_ms"`
	RetrySeconds int64  `json:"retry_after"`
	Category     string `json:"category"`
	Count        int64  `json:"count"`
	AccountID    int64  `json:"account_id"`
	GroupID      int64  `json:"group_id"`
}

func recordID(scope string, user, target int64) string {
	return fmt.Sprintf("%s:%d:%d", scope, user, target)
}

func parseRecordID(id string) (ActiveRecord, error) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return ActiveRecord{}, ErrInvalidKey
	}
	scope := parts[0]
	user, userErr := strconv.ParseInt(parts[1], 10, 64)
	target, targetErr := strconv.ParseInt(parts[2], 10, 64)
	validTarget := (scope == ScopeAccount && target > 0) || (scope == ScopeGroup && target >= 0) || (scope == ScopeSite && target == 0)
	if userErr != nil || targetErr != nil || user <= 0 || !validTarget || id != recordID(scope, user, target) {
		return ActiveRecord{}, ErrInvalidKey
	}
	return ActiveRecord{ID: id, UserID: user, Scope: scope, TargetID: target}, nil
}

const redisTime = `
local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
`

const pruneIndex = `
local stale = redis.call('ZRANGEBYSCORE', KEYS[2], '-inf', now, 'LIMIT', 0, 100)
if #stale > 0 then redis.call('ZREM', KEYS[2], unpack(stale)) end
`

var recordScript = redis.NewScript(redisTime + `
local raw = redis.call('GET', KEYS[1])
if not raw then return {0, 0} end
local c = cjson.decode(raw)
if c.version ~= ARGV[2] then return {0, 0} end
local prefix, user, account, group = ARGV[1], ARGV[3], ARGV[4], ARGV[5]
local observed = tonumber(ARGV[7])
if observed < now - tonumber(ARGV[9]) then return {0, 0} end
local scope, target = c.scope, account
if scope == 'group' then target = group end
local source = scope .. ':' .. user .. ':' .. target
local function cleared(id)
	return tonumber(redis.call('GET', prefix .. 'clear:' .. id) or '0') >= observed
end
if cleared(source) then return {0, 0} end
local countKey = prefix .. 'count:' .. c.mode .. ':' .. source
local function increment()
	local nextCount = redis.call('INCR', countKey)
	if nextCount == 1 then redis.call('PEXPIRE', countKey, c.window_hours * 3600000) end
	return nextCount
end
if c.mode ~= 'enforce' then return {increment(), 0} end
local count = tonumber(redis.call('GET', countKey) or '0') + 1
local duration = c.ladder_minutes[math.min(count, #c.ladder_minutes)] * 60000
if count > c.allowed_count then
	if c.overflow_scope == 'account' then
		scope, target = 'account', account
		duration = c.overflow_hours * 3600000
	elseif ARGV[8] == '0' then
		scope, target = 'site', '0'
		duration = c.overflow_hours * 3600000
	else
		duration = c.ladder_minutes[#c.ladder_minutes] * 60000
	end
end
local id = scope .. ':' .. user .. ':' .. target
if id ~= source and cleared(id) then return {0, 0} end
count = increment()
local untilAt = math.max(tonumber(redis.call('ZSCORE', KEYS[2], id) or '0'), now + duration)
local remaining = untilAt - now
local state = {scope = scope, target_id = target, user_id = user, until_ms = untilAt,
	category = ARGV[6], count = count, account_id = account, group_id = group}
redis.call('SET', prefix .. 'state:' .. id, cjson.encode(state), 'PX', remaining)
local sources = prefix .. 'sources:' .. id
redis.call('SADD', sources, source)
redis.call('PEXPIRE', sources, remaining)
redis.call('ZADD', KEYS[2], untilAt, id)
if scope ~= 'site' then
	local userIndex = prefix .. 'local:' .. user
	redis.call('ZADD', userIndex, untilAt, scope .. ':' .. target)
	redis.call('ZREMRANGEBYSCORE', userIndex, '-inf', now)
	local latest = redis.call('ZREVRANGE', userIndex, 0, 0, 'WITHSCORES')
	redis.call('PEXPIRE', userIndex, tonumber(latest[2]) - now)
end
` + pruneIndex + `
return {count, untilAt}
`)

type observation struct {
	version       string
	user, account int64
	group         int64
	category      string
	observed      time.Time
	siteExempt    bool
}

func (s *redisStore) record(ctx context.Context, event observation) ([]int64, error) {
	siteExempt := "0"
	if event.siteExempt {
		siteExempt = "1"
	}
	return recordScript.Run(ctx, s.write, []string{configKey, activeKey}, redisPrefix, event.version,
		event.user, event.account, event.group, event.category, event.observed.UnixMilli(), siteExempt, eventRetention.Milliseconds()).Int64Slice()
}

func (s *redisStore) site(ctx context.Context, user int64) (time.Duration, error) {
	return s.read.PTTL(ctx, redisPrefix+"state:"+recordID(ScopeSite, user, 0)).Result()
}

type localDeadlines struct {
	now    time.Time
	scores map[string]time.Duration
}

var localDeadlinesScript = redis.NewScript(redisTime + `
local scores = redis.call('ZRANGEBYSCORE', KEYS[1], '(' .. now, '+inf', 'WITHSCORES')
for i = 2, #scores, 2 do scores[i] = tonumber(scores[i]) - now end
return scores
`)

func (s *redisStore) local(ctx context.Context, user int64) (localDeadlines, error) {
	reply, err := localDeadlinesScript.Run(ctx, s.read, []string{redisPrefix + "local:" + strconv.FormatInt(user, 10)}).Slice()
	if err != nil {
		return localDeadlines{}, err
	}
	deadlines := localDeadlines{now: time.Now(), scores: make(map[string]time.Duration, len(reply)/2)}
	for i := 0; i+1 < len(reply); i += 2 {
		member, memberOK := reply[i].(string)
		milliseconds, durationOK := reply[i+1].(int64)
		if memberOK && durationOK {
			deadlines.scores[member] = time.Duration(milliseconds) * time.Millisecond
		}
	}
	return deadlines, nil
}

var activeScript = redis.NewScript(redisTime + pruneIndex + `
local after = '(' .. now
local members = redis.call('ZRANGEBYSCORE', KEYS[2], after, '+inf', 'LIMIT', ARGV[2], ARGV[3])
local result = {redis.call('ZCOUNT', KEYS[2], after, '+inf'), now}
for _, id in ipairs(members) do
	local state = redis.call('GET', ARGV[1] .. 'state:' .. id)
	if state then
		table.insert(result, id)
		table.insert(result, state)
	end
end
return result
`)

func (s *redisStore) active(ctx context.Context, offset, limit int) ([]ActiveRecord, int64, error) {
	items := make([]ActiveRecord, 0, limit)
	result, err := activeScript.Run(ctx, s.write, []string{configKey, activeKey}, redisPrefix, offset, limit).Slice()
	if err != nil {
		return nil, 0, err
	}
	if len(result) < 2 {
		return nil, 0, fmt.Errorf("invalid active cooldown reply")
	}
	total, _ := result[0].(int64)
	now, _ := result[1].(int64)
	for index := 2; index+1 < len(result); index += 2 {
		id, _ := result[index].(string)
		raw, _ := result[index+1].(string)
		var state struct {
			ActiveRecord
			UserID    int64 `json:"user_id,string"`
			TargetID  int64 `json:"target_id,string"`
			AccountID int64 `json:"account_id,string"`
			GroupID   int64 `json:"group_id,string"`
		}
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			return nil, 0, err
		}
		record := state.ActiveRecord
		record.ID, record.UserID, record.TargetID, record.AccountID, record.GroupID = id, state.UserID, state.TargetID, state.AccountID, state.GroupID
		record.RetrySeconds = (record.UntilMS - now + 999) / 1000
		items = append(items, record)
	}
	return items, total, nil
}

var clearScript = redis.NewScript(redisTime + `
local prefix, id, user, member = ARGV[1], ARGV[2], ARGV[3], ARGV[4]
local function clearCount(source)
	redis.call('DEL', prefix .. 'count:enforce:' .. source, prefix .. 'count:observe:' .. source)
	redis.call('SET', prefix .. 'clear:' .. source, now, 'PX', ARGV[5])
end
local sources = prefix .. 'sources:' .. id
for _, source in ipairs(redis.call('SMEMBERS', sources)) do clearCount(source) end
clearCount(id)
redis.call('DEL', prefix .. 'state:' .. id, sources)
redis.call('ZREM', KEYS[1], id)
redis.call('ZREM', prefix .. 'local:' .. user, member)
return 1
`)

func (s *redisStore) clear(ctx context.Context, record ActiveRecord) error {
	member := fmt.Sprintf("%s:%d", record.Scope, record.TargetID)
	return clearScript.Run(ctx, s.write, []string{activeKey}, redisPrefix, record.ID, record.UserID, member, eventRetention.Milliseconds()).Err()
}
