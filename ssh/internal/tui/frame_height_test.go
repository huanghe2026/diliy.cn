package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"geoyuan.cn/ssh/internal/store"
)

// 回归：鼠标滚轮滚动选择时出现内容行重复/下移残影。
// 根因是渲染帧高度超过 termHeight → AltScreen 终端滚动缓冲区 → 与 Bubble Tea
// 增量重绘错位。此测试锁定：任何尺寸下 Retry / Menu 帧都不得溢出 termHeight，
// 且菜单项不得在单帧内重复出现。
func TestRetryMenuNeverOverflowsTermHeight(t *testing.T) {
	sizes := []struct{ w, h int }{
		{35, 24}, {80, 24}, {100, 30}, {120, 30}, {140, 28}, {140, 30}, {140, 40}, {200, 50},
	}
	labels := []string{"重新挑战", "用 Web token", "切换用户", "退出用户", "退出连接"}
	for _, sz := range sizes {
		for _, phase := range []Phase{PhaseRetry, PhaseMenu} {
			m := Model{
				phase:      phase,
				termWidth:  sz.w,
				termHeight: sz.h,
				user:       &store.User{Username: "samhuang", Status: "pending"},
				retrySel:   1,
			}
			view := m.View()
			if strings.HasSuffix(view, "\n") {
				t.Errorf("%v @ %dx%d: View ends with newline; a full frame would scroll the terminal",
					phase, sz.w, sz.h)
			}
			plain := ansi.Strip(view)
			lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
			if len(lines) > sz.h {
				t.Errorf("%v @ %dx%d: frame is %d lines, exceeds termHeight %d",
					phase, sz.w, sz.h, len(lines), sz.h)
			}
			for _, lb := range labels {
				if c := strings.Count(plain, lb); c > 1 {
					t.Errorf("%v @ %dx%d: label %q duplicated %d times", phase, sz.w, sz.h, lb, c)
				}
			}
			// 每一行不得超过终端宽度（否则横向也会触发终端换行/错位）。
			// 仅校验 ≥60 列：极窄屏（<60）下 body 历史上未保证逐行适配，属另行处理的窄宽问题。
			if sz.w >= 60 {
				for i, ln := range lines {
					if got := ansi.StringWidth(ln); got > sz.w {
						t.Errorf("%v @ %dx%d line %d is %d cells wide (> %d)",
							phase, sz.w, sz.h, i+1, got, sz.w)
					}
				}
			}
		}
	}
}

// 紧凑头部在短终端仍须保留 geoyuan.com 品牌标识，且副标题不得溢出宽度。
func TestCompactHeaderKeepsBrandAndFitsWidth(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{35, 30}, {80, 24}, {140, 30}} {
		m := Model{phase: PhaseMenu, termWidth: sz.w, termHeight: sz.h}
		hb := m.headerBar()
		plain := ansi.Strip(hb)
		if !strings.Contains(plain, "geoyuan.com") {
			t.Errorf("%dx%d compact header lost geoyuan.com brand", sz.w, sz.h)
		}
		for i, ln := range strings.Split(strings.TrimRight(hb, "\n"), "\n") {
			if got := ansi.StringWidth(ln); got > sz.w {
				t.Errorf("%dx%d header line %d is %d cells wide (> %d)", sz.w, sz.h, i+1, got, sz.w)
			}
		}
	}
}

// 品牌 logo 分层：常见 30 行窗口必须显示完整实心方块 masthead，
// 不能因为防溢出被一刀切降级成单行 GEOYUAN；只有很矮的终端才紧凑化。
func TestHeaderLogoTierByHeight(t *testing.T) {
	cases := []struct {
		h         int
		wantBlock bool
		wantFull  bool // 完整 masthead：含 slogan
	}{
		{19, false, false},
		{24, true, false},
		{27, true, false},
		{28, true, true},
		{30, true, true},
		{40, true, true},
	}
	for _, tc := range cases {
		m := Model{phase: PhaseMenu, termWidth: 120, termHeight: tc.h}
		plain := ansi.Strip(m.headerBar())
		if got := strings.Contains(plain, "█"); got != tc.wantBlock {
			t.Errorf("h=%d block logo visible=%v; want %v", tc.h, got, tc.wantBlock)
		}
		if got := strings.Contains(plain, "Card your life"); got != tc.wantFull {
			t.Errorf("h=%d full masthead slogan visible=%v; want %v", tc.h, got, tc.wantFull)
		}
		if !strings.Contains(plain, "geoyuan.com") {
			t.Errorf("h=%d header lost geoyuan.com meta", tc.h)
		}
	}
}

// 完整 logo 回归：100x30 下保留 masthead 后，菜单 7 项仍须全部可见，
// 且不得出现正文折叠提示（通过压缩装饰空行腾出空间）。
func TestMenuKeepsAllItemsWithFullLogoAt30Rows(t *testing.T) {
	m := Model{phase: PhaseMenu, termWidth: 100, termHeight: 30}
	plain := ansi.Strip(m.View())
	if !strings.Contains(plain, "█") {
		t.Fatal("menu at 100x30 lost the block logo")
	}
	if strings.Contains(plain, "内容已折叠") {
		t.Error("menu at 100x30 should fit after blank-line compaction, but body was folded")
	}
	for _, item := range menuItems {
		if !strings.Contains(plain, item.label) {
			t.Errorf("menu item %q missing after height compaction", item.label)
		}
	}
}
