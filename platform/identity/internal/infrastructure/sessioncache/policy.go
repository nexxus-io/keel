package sessioncache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	vk "github.com/valkey-io/valkey-go"
)

const controlAvailable = serverClock + `
if redis.call('HGET',KEYS[1],'server')~=run then return redis.error_reply('authentication control unavailable') end
`

var beginPolicy = vk.NewLuaScript(controlAvailable + `
redis.call('HSET',KEYS[1],'policy','updating')
return 1`)
var publishPolicy = vk.NewLuaScript(controlAvailable + `
if redis.call('HGET',KEYS[1],'policy')=='updating' then
 redis.call('HSET',KEYS[1],'policy','ready','version',ARGV[1])
end
return 1`)

func (c *Cache) BeginPolicy(ctx context.Context) error {
	if err := beginPolicy.Exec(ctx, c.client, []string{c.control()}, nil).Error(); err != nil {
		return unavailable
	}
	return nil
}
func (c *Cache) PublishPolicy(ctx context.Context) error {
	var id [24]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	if err := publishPolicy.Exec(ctx, c.client, []string{c.control()}, []string{hex.EncodeToString(id[:])}).Error(); err != nil {
		return unavailable
	}
	return nil
}

var policySnapshot = vk.NewLuaScript(requireControl + `
local version=redis.call('HGET',KEYS[1],'version')
if not version then return redis.error_reply('authorization generation unavailable') end
local snapshot=redis.call('HMGET',KEYS[2],'version','permissions')
if snapshot[1]==version then return {version,snapshot[2]} end
return {version}`)

func (c *Cache) PolicySnapshot(ctx context.Context, subject string) (string, []string, error) {
	out, err := policySnapshot.Exec(ctx, c.client, []string{c.control(), c.prefix + "permissions:" + subject}, nil).AsStrSlice()
	if err != nil || len(out) < 1 || len(out) > 2 {
		return "", nil, unavailable
	}
	if len(out) == 1 {
		return out[0], nil, nil
	}
	var grants []string
	if json.Unmarshal([]byte(out[1]), &grants) != nil || grants == nil {
		return "", nil, unavailable
	}
	return out[0], grants, nil
}

var savePolicy = vk.NewLuaScript(requireControl + `
if redis.call('HGET',KEYS[1],'version')~=ARGV[1] then return 0 end
redis.call('HSET',KEYS[2],'version',ARGV[1],'permissions',ARGV[2])
redis.call('PEXPIRE',KEYS[2],ARGV[3])
return 1`)

func (c *Cache) SavePolicy(ctx context.Context, subject, version string, grants []string, ttl time.Duration) error {
	data, err := json.Marshal(grants)
	if err != nil {
		return err
	}
	n, err := savePolicy.Exec(ctx, c.client, []string{c.control(), c.prefix + "permissions:" + subject}, []string{version, string(data), millis(ttl.Milliseconds())}).ToInt64()
	if err != nil || n != 1 {
		return unavailable
	}
	return nil
}

var needsRecovery = vk.NewLuaScript(controlAvailable + `
if redis.call('HGET',KEYS[1],'policy')=='updating' then return 1 end
return 0`)

func (c *Cache) NeedsPolicyRecovery(ctx context.Context) (bool, error) {
	n, err := needsRecovery.Exec(ctx, c.client, []string{c.control()}, nil).ToInt64()
	if err != nil {
		return false, unavailable
	}
	return n == 1, nil
}
