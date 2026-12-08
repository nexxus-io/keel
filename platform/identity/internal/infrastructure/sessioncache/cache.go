// Package sessioncache stores opaque credential digests and distributed sessions.
package sessioncache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"time"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	vk "github.com/valkey-io/valkey-go"
)

type Cache struct {
	client vk.Client
	prefix string
}

var validPrefix = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,100}$`)
var unavailable = errors.New("identity session cache unavailable")

func New(c vk.Client, prefix string) (*Cache, error) {
	if c == nil || !validPrefix.MatchString(prefix) {
		return nil, errors.New("standalone session cache and explicit key prefix required")
	}
	return &Cache{c, prefix + "{auth}:v2:"}, nil
}
func (c *Cache) epoch(id, version string) string { return c.prefix + "user:" + id + ":" + version }
func (c *Cache) session(id string) string        { return c.prefix + "session:" + id }
func (c *Cache) control() string                 { return c.prefix + "control" }

const serverClock = `
local t=redis.call('TIME')
local now=tonumber(t[1])*1000+math.floor(tonumber(t[2])/1000)
local run=string.match(redis.call('INFO','server'),'run_id:([0-9a-f]+)')
if not run then return redis.error_reply('server identity unavailable') end
`

var initialize = vk.NewLuaScript(serverClock + `
if redis.call('HGET',KEYS[1],'server')~=run or not redis.call('HGET',KEYS[1],'version') then
 redis.call('HSET',KEYS[1],'server',run,'epoch',ARGV[1],'policy','ready','version',ARGV[1])
end
return 1`)

// Initialize is called by an explicit maintenance operation. Losing the control
// hash never lets a normal request bootstrap old sessions.
func (c *Cache) Initialize(ctx context.Context) error {
	var id [32]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	if err := initialize.Exec(ctx, c.client, []string{c.control()}, []string{hex.EncodeToString(id[:])}).Error(); err != nil {
		return unavailable
	}
	return nil
}

const requireControl = serverClock + `
local store=redis.call('HGET',KEYS[1],'epoch')
if not store or redis.call('HGET',KEYS[1],'server')~=run or redis.call('HGET',KEYS[1],'policy')~='ready' then
 return redis.error_reply('authentication control unavailable')
end
`

var check = vk.NewLuaScript(controlAvailable + `return 1`)

func (c *Cache) Check(ctx context.Context) error {
	if err := check.Exec(ctx, c.client, []string{c.control()}, nil).Error(); err != nil {
		return unavailable
	}
	return nil
}

var create = vk.NewLuaScript(requireControl + `
local expiry=math.min(tonumber(ARGV[4]),now+tonumber(ARGV[5]))
if expiry<=now or redis.call('EXISTS',KEYS[2])~=0 then return {} end
redis.call('SET',KEYS[3],ARGV[8],'NX','PXAT',tonumber(ARGV[4]))
redis.call('PEXPIREAT',KEYS[3],tonumber(ARGV[4]),'GT')
local accessExpiry=math.min(expiry,now+tonumber(ARGV[6]))
redis.call('HSET',KEYS[2],'store',store,'user',ARGV[1],'version',ARGV[2],
 'generation',redis.call('GET',KEYS[3]),'refresh',ARGV[3],'absolute',ARGV[4],
 'access',ARGV[7],'accessExpiry',accessExpiry,'refreshExpiry',expiry,
 'created',now,'last',now,'count',0,'login',ARGV[9],'admin',ARGV[10],'initial',ARGV[11])
redis.call('PEXPIREAT',KEYS[2],expiry)
redis.call('ZADD',KEYS[4],expiry,ARGV[8])
redis.call('PEXPIREAT',KEYS[4],tonumber(ARGV[4]),'GT')
if redis.call('PTTL',KEYS[4])<0 then redis.call('PEXPIREAT',KEYS[4],ARGV[4]) end
return {expiry,accessExpiry}`)

func (c *Cache) Create(ctx context.Context, s domain.Session) (domain.Session, error) {
	p := s.Principal
	version := strconv.FormatInt(p.AccountVersion, 10)
	values, err := create.Exec(ctx, c.client, []string{c.control(), c.session(p.SessionID), c.epoch(p.AccountID, version), c.index(p.AccountID)}, []string{
		p.AccountID, version, hex.EncodeToString(s.RefreshHash[:]), millis(s.ExpiresAt.UnixMilli()), millis(s.RefreshTTL.Milliseconds()), millis(s.AccessTTL.Milliseconds()), hex.EncodeToString(s.AccessHash[:]), p.SessionID, s.Account.Login, strconv.FormatBool(s.Account.SuperAdmin), strconv.FormatBool(s.Account.MustChangePassword),
	}).AsIntSlice()
	if err != nil || len(values) != 2 {
		return s, unavailable
	}
	s.ExpiresAt = time.UnixMilli(values[0])
	s.Principal.AccessExpiresAt = time.UnixMilli(values[1])
	return s, nil
}

func millis(n int64) string             { return strconv.FormatInt(n, 10) }
func (c *Cache) index(id string) string { return c.prefix + "sessions:" + id }

// Valkey is standalone. The epoch key is derived from identifiers stored by
// Keel at login. All keys are in the same authentication namespace.
const loadSession = `
local s=redis.call('HMGET',KEYS[2],'store','user','version','generation','absolute','access','accessExpiry','refresh','refreshExpiry','previous','last','count','window','burst')
if s[1]~=store or not s[2] or tonumber(s[5])<=now or tonumber(s[9])<=now or
 redis.call('GET',ARGV[1]..s[2]..':'..s[3])~=s[4] then return invalid end
`

var authenticate = vk.NewLuaScript(requireControl + `local invalid={'invalid'}
` + loadSession + `
if s[6]~=ARGV[2] then
 if s[10]==ARGV[2] then return {'rotated'} end
 return {'invalid'}
end
if tonumber(s[7])<=now then return {'expired'} end
return {s[2],s[3],s[7]}`)

func (c *Cache) Authenticate(ctx context.Context, id string, digest [32]byte) (domain.Principal, error) {
	values, err := authenticate.Exec(ctx, c.client, []string{c.control(), c.session(id)}, []string{c.prefix + "user:", hex.EncodeToString(digest[:])}).AsStrSlice()
	if err != nil {
		return domain.Principal{}, unavailable
	}
	if len(values) == 1 {
		switch values[0] {
		case "expired":
			return domain.Principal{}, domain.ErrAccessExpired
		case "rotated":
			return domain.Principal{}, domain.ErrAccessRotated
		}
	}
	p, err := principal(values, id)
	if err != nil {
		return p, err
	}
	return p, nil
}

func principal(values []string, id string) (domain.Principal, error) {
	if len(values) < 3 {
		return domain.Principal{}, domain.ErrInvalidSession
	}
	version, err := strconv.ParseInt(values[1], 10, 64)
	if err != nil {
		return domain.Principal{}, unavailable
	}
	expires, err := strconv.ParseInt(values[2], 10, 64)
	if err != nil {
		return domain.Principal{}, unavailable
	}
	return domain.Principal{AccountID: values[0], SessionID: id, AccountVersion: version, AccessExpiresAt: time.UnixMilli(expires)}, nil
}

var rotate = vk.NewLuaScript(requireControl + `local invalid={'invalid'}
` + loadSession + `
if s[8]~=ARGV[2] then
 if redis.call('HEXISTS',KEYS[3],ARGV[2])==1 then
  redis.call('DEL',KEYS[2])
  redis.call('ZREM',ARGV[7]..s[2],ARGV[8])
  return {'replay',s[2]}
 end
 return {'invalid'}
end
local window=tonumber(s[13]) or 0
local burst=tonumber(s[14]) or 0
if now-window>=1000 then window=now;burst=0 end
if tonumber(s[12])>=10000 or burst>=16 then return {'limited'} end
local expiry=math.min(tonumber(s[5]),now+tonumber(ARGV[5]))
local accessExpiry=math.min(expiry,now+tonumber(ARGV[6]))
redis.call('HSET',KEYS[3],ARGV[2],1)
redis.call('PEXPIREAT',KEYS[3],s[5])
redis.call('HSET',KEYS[2],'previous',s[6],'access',ARGV[3],'refresh',ARGV[4],
 'accessExpiry',accessExpiry,'refreshExpiry',expiry,'last',now,'window',window,'burst',burst+1)
redis.call('HINCRBY',KEYS[2],'count',1)
redis.call('PEXPIREAT',KEYS[2],expiry)
redis.call('ZADD',ARGV[7]..s[2],expiry,ARGV[8])
return {s[2],s[3],tostring(accessExpiry),tostring(expiry)}`)

func (c *Cache) Rotate(ctx context.Context, id string, old, nextAccess, nextRefresh [32]byte, access, refresh time.Duration) (domain.Session, error) {
	values, err := rotate.Exec(ctx, c.client, []string{c.control(), c.session(id), c.prefix + "used:" + id}, []string{
		c.prefix + "user:", hex.EncodeToString(old[:]), hex.EncodeToString(nextAccess[:]), hex.EncodeToString(nextRefresh[:]), millis(refresh.Milliseconds()), millis(access.Milliseconds()), c.prefix + "sessions:", id,
	}).AsStrSlice()
	if err != nil {
		return domain.Session{}, unavailable
	}
	if len(values) == 2 && values[0] == "replay" {
		slog.Warn("identity refresh credential replay", "account_id", values[1])
		return domain.Session{}, domain.ErrRefreshReused
	}
	if len(values) == 1 && values[0] == "limited" {
		return domain.Session{}, domain.ErrRefreshLimited
	}
	p, err := principal(values, id)
	if err != nil {
		return domain.Session{}, err
	}
	if len(values) != 4 {
		return domain.Session{}, unavailable
	}
	expires, err := strconv.ParseInt(values[3], 10, 64)
	if err != nil {
		return domain.Session{}, unavailable
	}
	return domain.Session{Principal: p, ExpiresAt: time.UnixMilli(expires)}, nil
}

var active = vk.NewLuaScript(requireControl + `local invalid=0
` + loadSession + `
if s[2]==ARGV[2] and s[3]==ARGV[3] then return 1 end
return 0`)

func (c *Cache) Active(ctx context.Context, p domain.Principal) (bool, error) {
	n, err := active.Exec(ctx, c.client, []string{c.control(), c.session(p.SessionID)}, []string{c.prefix + "user:", p.AccountID, millis(p.AccountVersion)}).ToInt64()
	if err != nil {
		return false, unavailable
	}
	return n == 1, nil
}

var revoke = vk.NewLuaScript(`
if redis.call('HGET',KEYS[1],'user')==ARGV[1] then
 redis.call('DEL',KEYS[1])
 redis.call('ZREM',KEYS[2],ARGV[2])
end
return 1`)

func (c *Cache) Revoke(ctx context.Context, p domain.Principal) error {
	if err := revoke.Exec(ctx, c.client, []string{c.session(p.SessionID), c.index(p.AccountID)}, []string{p.AccountID, p.SessionID}).Error(); err != nil {
		return unavailable
	}
	return nil
}
func (c *Cache) InvalidateAccount(ctx context.Context, id string, version int64) error {
	if err := c.client.Do(ctx, c.client.B().Del().Key(c.epoch(id, millis(version))).Build()).Error(); err != nil {
		return unavailable
	}
	return nil
}

var refreshPrincipal = vk.NewLuaScript(requireControl + `local invalid={'invalid'}
` + loadSession + `
if s[8]~=ARGV[2] then return invalid end
return {s[2],s[3],s[9]}`)

func (c *Cache) IdentifyRefresh(ctx context.Context, sid string, digest [32]byte) (domain.Principal, error) {
	values, err := refreshPrincipal.Exec(ctx, c.client, []string{c.control(), c.session(sid)}, []string{c.prefix + "user:", hex.EncodeToString(digest[:])}).AsStrSlice()
	if err != nil {
		return domain.Principal{}, unavailable
	}
	return principal(values, sid)
}

var list = vk.NewLuaScript(requireControl + `
local stale=redis.call('ZRANGEBYSCORE',KEYS[2],'-inf',now,'LIMIT',0,100)
for _,id in ipairs(stale) do redis.call('ZREM',KEYS[2],id) end
local ids=redis.call('ZREVRANGE',KEYS[2],0,99)
local out={}
local generation=redis.call('GET',KEYS[3])
for _,id in ipairs(ids) do
 local s=redis.call('HMGET',ARGV[1]..id,'user','version','generation','store','created','last','refreshExpiry','absolute')
 if s[1]==ARGV[2] and s[2]==ARGV[3] and s[3]==generation and s[4]==store then
  out[#out+1]=id
  for i=5,8 do out[#out+1]=s[i] end
 else
  redis.call('ZREM',KEYS[2],id)
 end
end
return out`)

func (c *Cache) List(ctx context.Context, p domain.Principal) ([]domain.SessionInfo, error) {
	v := millis(p.AccountVersion)
	data, err := list.Exec(ctx, c.client, []string{c.control(), c.index(p.AccountID), c.epoch(p.AccountID, v)}, []string{c.prefix + "session:", p.AccountID, v}).AsStrSlice()
	if err != nil || len(data)%5 != 0 {
		return nil, unavailable
	}
	out := make([]domain.SessionInfo, 0, len(data)/5)
	for i := 0; i < len(data); i += 5 {
		var dates [4]time.Time
		for j := range dates {
			ms, err := strconv.ParseInt(data[i+j+1], 10, 64)
			if err != nil {
				return nil, unavailable
			}
			dates[j] = time.UnixMilli(ms).UTC()
		}
		out = append(out, domain.SessionInfo{ID: data[i], Current: data[i] == p.SessionID, CreatedAt: dates[0], LastRefreshAt: dates[1], RefreshExpiresAt: dates[2], AbsoluteExpiresAt: dates[3]})
	}
	return out, nil
}

var info = vk.NewLuaScript(requireControl + `local invalid={}
` + loadSession + `
if s[2]~=ARGV[2] or s[3]~=ARGV[3] then return invalid end
return redis.call('HMGET',KEYS[2],'login','admin','initial')`)

func (c *Cache) Account(ctx context.Context, p domain.Principal) (domain.Account, error) {
	a, err := info.Exec(ctx, c.client, []string{c.control(), c.session(p.SessionID)}, []string{c.prefix + "user:", p.AccountID, millis(p.AccountVersion)}).AsStrSlice()
	if err != nil {
		return domain.Account{}, unavailable
	}
	if len(a) != 3 {
		return domain.Account{}, domain.ErrInvalidSession
	}
	return domain.Account{ID: p.AccountID, Login: a[0], SuperAdmin: a[1] == "true", MustChangePassword: a[2] == "true", Enabled: true, Version: p.AccountVersion}, nil
}
