package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *adaptiveHistoryStore) CloseMinutes() error { return s.minutes.Close() }

const minutePrefix = "gateway:adaptive:{overall-v1}:"

// Each writer retries its immutable batch before advancing. Its watermark
// outlives every minute that the batch could still contribute.
const mergeMinutes = `
if tonumber(redis.call('GET',KEYS[1]) or '0')>=tonumber(ARGV[1]) then return 0 end
local now=tonumber(ARGV[2])
local pending={}
for _,m in ipairs(cjson.decode(ARGV[3])) do
 if m.Minute>now-1440 and m.Minute<=now then
  local key=ARGV[4]..m.Identity
  local slot=tostring(m.Minute%1440)
  pending[key]=pending[key] or {}
  local prev=pending[key][slot]
  if not prev then
   local value=redis.call('HGET',key,slot)
   if value then prev=cjson.decode(value) end
  end
  if prev and prev.Minute==m.Minute then
   for _,field in ipairs({'Count','Failures','Weight','Points'}) do m[field]=prev[field]+m[field] end
  end
  if not prev or prev.Minute<=m.Minute then pending[key][slot]=m end
 end
end
for key,slots in pairs(pending) do
 for slot,m in pairs(slots) do redis.call('HSET',key,slot,cjson.encode(m)) end
 redis.call('EXPIRE',key,86400)
end
redis.call('SET',KEYS[1],ARGV[1],'EX',90000)
return 1
`

func (s *adaptiveHistoryStore) MergeMinutes(ctx context.Context, writer string, seq uint64, batch []service.AdaptiveMinute) error {
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	return s.minutes.Eval(ctx, mergeMinutes, []string{minutePrefix + "writer:" + writer}, seq, time.Now().Unix()/60, data, minutePrefix).Err()
}
func (s *adaptiveHistoryStore) ReadMinutes(ctx context.Context, ids []string, consume func(service.AdaptiveMinute)) error {
	for _, id := range ids {
		rows, err := s.minutes.HVals(ctx, minutePrefix+id).Result()
		if err != nil {
			return err
		}
		for _, v := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			var m service.AdaptiveMinute
			if err = json.Unmarshal([]byte(v), &m); err != nil {
				return err
			}
			if m.Identity != id || m.Count <= 0 || m.Weight <= 0 || m.Failures < 0 || m.Failures > m.Count {
				return fmt.Errorf("invalid adaptive minute")
			}
			consume(m)
		}
	}
	return ctx.Err()
}
