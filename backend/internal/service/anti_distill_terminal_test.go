package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const antiDistillTestDeviceID = "4f9a1c2b3d4e5f60718293a4b5c6d7e8f9a0b1c2d3e4f5061728394a5b6c7d8e"

func antiDistillDeviceBody(deviceID string) string {
	return `{"model":"claude-opus-5-5","metadata":{"user_id":"{\"device_id\":\"` + deviceID +
		`\",\"account_uuid\":\"\",\"session_id\":\"0b6b1c55-4c0e-4f53-9b3a-3a1b2c3d4e5f\"}"},"messages":[{"role":"user","content":"hello"}]}`
}

func TestExtractAntiDistillDeviceID(t *testing.T) {
	require.Equal(t, antiDistillTestDeviceID, ExtractAntiDistillDeviceID([]byte(antiDistillDeviceBody(strings.ToUpper(antiDistillTestDeviceID)))))
	legacy := `{"metadata":{"user_id":"user_` + antiDistillTestDeviceID + `_account__session_0b6b1c55-4c0e-4f53-9b3a-3a1b2c3d4e5f"}}`
	require.Equal(t, antiDistillTestDeviceID, ExtractAntiDistillDeviceID([]byte(legacy)))
	require.Empty(t, ExtractAntiDistillDeviceID([]byte(`{"metadata":{"user_id":"plain-user"}}`)))
	require.Empty(t, ExtractAntiDistillDeviceID([]byte(`{"messages":[]}`)))
	require.Empty(t, ExtractAntiDistillDeviceID(nil))

	require.Empty(t, NormalizeAntiDistillDeviceID("short"))
	require.Empty(t, NormalizeAntiDistillDeviceID("bad id with spaces"))
	require.Equal(t, "abcdef12-3456", NormalizeAntiDistillDeviceID("  ABCDEF12-3456 "))
}

func TestAntiDistillTerminalBlockIgnoresSwitchAndGroupScope(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.Enabled = false
	cfg.GroupIDs = []int64{14}
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()

	in := antiDistillTestInput(antiDistillDeviceBody(antiDistillTestDeviceID), "t1")
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), in))

	_, err := f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: strings.ToUpper(antiDistillTestDeviceID), Note: " 批量抓取 "})
	require.NoError(t, err)

	d := f.svc.Check(ctx, newAntiDistillGin(), in)
	require.NotNil(t, d)
	require.True(t, d.Blocked)
	require.Equal(t, http.StatusForbidden, d.StatusCode)
	require.Equal(t, AntiDistillRuleTerminal, d.Rule)
	require.Contains(t, d.Message, antiDistillTestDeviceID[:12])

	require.Len(t, f.logs.logs, 1)
	log := f.logs.logs[0]
	require.Equal(t, AntiDistillActionTerminalBlock, log.Action)
	require.NotNil(t, log.EngineMeta)
	require.Equal(t, antiDistillTestDeviceID, log.EngineMeta.DeviceID)

	// 其他终端、没有 device_id 的请求不受影响
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(antiDistillDeviceBody("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"), "t2")))
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(`{"messages":[{"role":"user","content":"hi"}]}`, "t3")))
}

func TestAntiDistillTerminalBlockUserScopeAndLogThrottle(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()
	_, err := f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: antiDistillTestDeviceID, UserID: 999})
	require.NoError(t, err)

	in := antiDistillTestInput(antiDistillDeviceBody(antiDistillTestDeviceID), "s1")
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), in), "其他用户名下的封禁不影响 374")

	_, err = f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: antiDistillTestDeviceID, UserID: 374})
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		require.NotNil(t, f.svc.Check(ctx, newAntiDistillGin(), in))
	}
	require.Len(t, f.logs.logs, 1, "同一终端一分钟内只记一条")
	require.Contains(t, f.logs.logs[0].Error, "scope=user:374")

	f.advance(61 * time.Second)
	require.NotNil(t, f.svc.Check(ctx, newAntiDistillGin(), in))
	require.Len(t, f.logs.logs, 2)
}

func TestAntiDistillTerminalBlockAdminCRUD(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()

	_, err := f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: "x"})
	require.Error(t, err)
	_, err = f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: antiDistillTestDeviceID, UserID: -1})
	require.Error(t, err)

	first, err := f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: antiDistillTestDeviceID, Note: "a"})
	require.NoError(t, err)
	f.advance(time.Hour)
	_, err = f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", UserID: 384})
	require.NoError(t, err)
	updated, err := f.svc.AddTerminalBlock(ctx, AntiDistillTerminalBlock{DeviceID: antiDistillTestDeviceID, Note: strings.Repeat("备", 300)})
	require.NoError(t, err)
	require.Equal(t, first.CreatedAt, updated.CreatedAt, "更新时保留原创建时间")
	require.LessOrEqual(t, len([]rune(updated.Note)), antiDistillTerminalNoteRunes+1)

	items, err := f.svc.ListTerminalBlocks(ctx)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, int64(384), items[0].UserID, "按创建时间倒序")

	removed, err := f.svc.RemoveTerminalBlock(ctx, antiDistillTestDeviceID, 0)
	require.NoError(t, err)
	require.True(t, removed)
	removed, err = f.svc.RemoveTerminalBlock(ctx, antiDistillTestDeviceID, 0)
	require.NoError(t, err)
	require.False(t, removed)
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(antiDistillDeviceBody(antiDistillTestDeviceID), "c1")))

	items, err = f.svc.ListTerminalBlocks(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
}

func TestParseAntiDistillTerminalBlocklistDropsInvalid(t *testing.T) {
	entries, err := parseAntiDistillTerminalBlocklist(`[{"device_id":"BAD ID"},{"device_id":"` + antiDistillTestDeviceID + `","user_id":-3},{"device_id":"ABCDEF1234","user_id":5}]`)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "abcdef1234", entries[0].DeviceID)
	_, err = parseAntiDistillTerminalBlocklist(`{`)
	require.Error(t, err)
	entries, err = parseAntiDistillTerminalBlocklist("")
	require.NoError(t, err)
	require.Nil(t, entries)
}
