package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"geoyuan.cn/ssh/internal/store"
)

func newOnboardingTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir() + "/onboarding.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestEnsureUserCreatesAutoIDWithoutQuiz(t *testing.T) {
	s := newOnboardingTestStore(t)
	user, created, err := EnsureUser(s, "SHA256:test-fingerprint")
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first login should create a user")
	}
	if user.Status != store.StatusPending {
		t.Fatalf("new identity status=%q, want pending team status", user.Status)
	}
	if !strings.HasPrefix(user.Username, "gy-") || len(user.Username) != 13 {
		t.Fatalf("generated username=%q, want gy- plus 10 lowercase hex chars", user.Username)
	}

	again, created, err := EnsureUser(s, "SHA256:test-fingerprint")
	if err != nil {
		t.Fatal(err)
	}
	if created || again.ID != user.ID || again.Username != user.Username {
		t.Fatal("second login must reuse the fingerprint identity")
	}
}

func TestEnsureUserRetriesGeneratedNameCollision(t *testing.T) {
	s := newOnboardingTestStore(t)
	if _, err := s.CreateUser("gy-0000000000", "other-fp", "", "", "zh"); err != nil {
		t.Fatal(err)
	}
	user, created, err := EnsureUser(s, "collision-fp")
	if err != nil {
		t.Fatal(err)
	}
	if !created || user.Username == "gy-0000000000" {
		t.Fatalf("collision should generate another ID, got %+v", user)
	}
}

func TestNewUserSkipsRegistrationAndEntersWelcome(t *testing.T) {
	s := newOnboardingTestStore(t)
	user, _, err := EnsureUser(s, "new-fp")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, nil, "new-fp", user, nil, nil, "127.0.0.1", "", "杭州, 中国")
	if m.phase != PhaseWelcome {
		t.Fatalf("phase=%v, want PhaseWelcome", m.phase)
	}
}

func TestWelcomePresentsGeoyuanAssetAndFreePreview(t *testing.T) {
	s := newOnboardingTestStore(t)
	user, _, err := EnsureUser(s, "welcome-fp")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, nil, "welcome-fp", user, nil, nil, "127.0.0.1", "", "杭州, 中国")
	m.termWidth, m.termHeight = 100, 30
	plain := ansi.Strip(m.View())
	for _, want := range []string{
		"你的永久地理数字资产",
		"世界是块方格布，涂上你的色彩",
		user.Username,
		"免费预览",
		"尚未上链",
		"H3 0x",
		"30.27",
		"✓ 身份已创建",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("welcome missing %q\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "尚未通过准入测试") || strings.Contains(plain, "30 道题") {
		t.Fatal("welcome must not present AI TEST as a prerequisite for Geoyuan")
	}
	if strings.Contains(plain, "内容已折叠") {
		t.Fatalf("welcome CTA must stay visible at 100x30\n%s", plain)
	}
	if got := strings.Count(plain, "Card your life"); got > 1 {
		t.Fatalf("welcome repeats hero slogan %d times; header already contains it", got)
	}
}

func TestMenuHasAITestSubmenuAndReturns(t *testing.T) {
	s := newOnboardingTestStore(t)
	user, _, err := EnsureUser(s, "menu-fp")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, nil, "menu-fp", user, nil, nil, "127.0.0.1", "", "")
	m.phase = PhaseMenu
	m.termWidth, m.termHeight = 100, 30

	idx := -1
	for i, item := range menuItems {
		if strings.Contains(item.label, "AI TEST") {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("main menu missing AI TEST")
	}
	m.menuCursor = idx
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm := updated.(Model)
	if mm.phase != PhaseAITest {
		t.Fatalf("enter AI TEST phase=%v, want PhaseAITest", mm.phase)
	}
	plain := ansi.Strip(mm.View())
	for _, want := range []string{"开发者团队准入测试", "开始测试", "Web token", "返回主菜单"} {
		if !strings.Contains(plain, want) {
			t.Errorf("AI TEST submenu missing %q", want)
		}
	}

	updated, _ = mm.Update(tea.KeyMsg{Type: tea.KeyEsc})
	back := updated.(Model)
	if back.phase != PhaseMenu {
		t.Fatalf("Esc from AI TEST phase=%v, want PhaseMenu", back.phase)
	}
}

func TestPendingUserCanEnterGeoyuanWithoutApproval(t *testing.T) {
	s := newOnboardingTestStore(t)
	user, _, err := EnsureUser(s, "pending-fp")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, nil, "pending-fp", user, nil, nil, "127.0.0.1", "", "")
	m.phase = PhaseMenu
	m.menuCursor = 1 // 我的卡片：不应因 pending 被拦到 Retry
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm := updated.(Model)
	if mm.phase != PhaseMyCards {
		t.Fatalf("pending user blocked at phase=%v, want PhaseMyCards", mm.phase)
	}
}

func TestAITestMouseWheelChangesSelectionWithoutLeavingPage(t *testing.T) {
	m := Model{phase: PhaseAITest, aiTestSel: 0, termWidth: 100, termHeight: 30}
	updated, _ := m.handleMouse(tea.MouseMsg{Type: tea.MouseWheelDown})
	mm := updated.(Model)
	if mm.aiTestSel != 1 || mm.phase != PhaseAITest {
		t.Fatalf("wheel down sel=%d phase=%v", mm.aiTestSel, mm.phase)
	}
	updated, _ = mm.handleMouse(tea.MouseMsg{Type: tea.MouseWheelUp})
	mm = updated.(Model)
	if mm.aiTestSel != 0 {
		t.Fatalf("wheel up sel=%d, want 0", mm.aiTestSel)
	}
}

func TestIdentityExplainsSSHKeyChangeWithoutDeletingUser(t *testing.T) {
	s := newOnboardingTestStore(t)
	user, _, err := EnsureUser(s, "identity-fp")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, nil, "identity-fp", user, nil, nil, "127.0.0.1", "", "")
	m.phase = PhaseMenu
	m.menuCursor = 4
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm := updated.(Model)
	if mm.phase != PhaseIdentity {
		t.Fatalf("phase=%v, want PhaseIdentity", mm.phase)
	}
	plain := ansi.Strip(mm.View())
	for _, want := range []string{user.Username, "ssh-keygen", "新的 SSH 密钥", "不会被删除"} {
		if !strings.Contains(plain, want) {
			t.Errorf("identity view missing %q", want)
		}
	}
	again, err := s.GetUserByID(user.ID)
	if err != nil || again == nil {
		t.Fatalf("opening identity must not delete account: user=%v err=%v", again, err)
	}
}

func TestAITestViewFitsCommonTerminal(t *testing.T) {
	m := Model{
		phase: PhaseAITest, termWidth: 100, termHeight: 30,
		user: &store.User{Username: "gy-test", Status: store.StatusPending},
	}
	plain := ansi.Strip(m.View())
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	if len(lines) > 30 {
		t.Fatalf("AI TEST view has %d lines > 30", len(lines))
	}
	if strings.HasSuffix(m.View(), "\n") {
		t.Fatal("View must not end with newline")
	}
}
