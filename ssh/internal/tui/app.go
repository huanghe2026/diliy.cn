// Package tui 实现 geoyuan AI 招募 + 私密聊天室的终端交互界面（bubbletea）。
//
// 视觉设计：
//   - 统一 header bar：logo + 阶段标题 + 用户信息（用户名/IP/在线）
//   - 彩色 256 色 palette，渐变感的欢迎页 / 结果页
//   - 结果页：恭喜画面 + 分数仪表盘 + 答题回顾
//   - 聊天室：消息气泡风格，区分自己/他人/DM
package tui

import (
	"fmt"
	"log"
	"math/big"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	help "github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"geoyuan.cn/ssh/internal/card"
	"geoyuan.cn/ssh/internal/chat"
	"geoyuan.cn/ssh/internal/geo"
	"geoyuan.cn/ssh/internal/h3"
	"geoyuan.cn/ssh/internal/questiongen"
	"geoyuan.cn/ssh/internal/questions"
	"geoyuan.cn/ssh/internal/store"
	"geoyuan.cn/ssh/internal/wallet"
)

// PassThreshold 通过阈值
const PassThreshold = 24
const QuizCount = 30

// QuizTimeLimit 每题倒计时时长（答不完自动跳到下一题）
const QuizTimeLimit = 60 * time.Second

// Phase TUI 阶段
type Phase int

const (
	PhaseRegister    Phase = iota
	PhaseQuizLoading       // 🔁 NEW: AI 试题生成中（异步 loading）
	PhaseQuiz
	PhaseResult
	PhaseReview // 📖 答案解析（逐题复盘，看正确答案）
	PhaseWelcome
	PhaseRetry
	PhaseAITest
	PhaseIdentity
	PhaseChat
	PhaseMenu        // 主菜单（Welcome 后进入）
	PhaseMintCard    // Mint GeoyuanCard 视图
	PhaseMyCards     // 我的卡片列表
	PhaseMarket      // 全市场挂售浏览
	PhaseListCard    // 把自己的卡挂售
	PhaseCardDetail  // 单张卡片详情（Market/MyCards/Discover 复用）
	PhaseDiscover    // 全网卡片浏览（遍历链上所有已铸卡片）
	PhaseProfile     // 个人主页（他人资料 + 全部卡）
	PhaseQuitConfirm // ⚠️ 退出确认弹窗（防误触）
	PhaseHelp        // ? 帮助浮层（覆盖任意页面之上）
)

// ═══════════════════════════════════════════════
//  🎨 Color Palette — 全部移到 styles.go 统一管理
// ═══════════════════════════════════════════════

// ═══════════════════════════════════════════════
//  📐 Reusable Styles — 全部移到 styles.go 统一管理
// ═══════════════════════════════════════════════

// usernameRe / displayNameRe 定义在 updateRegister() 前的 var block 里

// ═══════════════════════════════════════════════
//
//	Model
//
// ═══════════════════════════════════════════════
type Model struct {
	store     *store.Store
	generator *questiongen.Generator
	fp        string
	user      *store.User
	phase     Phase
	prevPhase Phase // 帮助浮层关闭后回去的阶段

	// 🧭 终端尺寸（WindowSizeMsg 注入）— 用来让 View() 自适应
	termWidth  int
	termHeight int

	// 连接信息（UI 展示用）
	remoteIP   string
	remoteHost string
	geoLoc     string // 地理位置 (e.g. "Hangzhou, China")

	// 注册向导（4 个字段）
	nameInput    textinput.Model // field 0: username
	displayInput textinput.Model // field 1: display name (optional)
	taglineInput textinput.Model // field 2: tagline (optional)
	langCursor   int             // field 3: 0=zh 1=en
	registerStep int             // 0-3 当前字段
	inputErr     string

	// 答题
	questions   []questions.Question
	cursor      int
	selected    int
	answers     []int
	quizSource  string // "AI" 或 "LOCAL" — 用户知道当前题目来源
	showExplain bool   // 答题界面内联显示当前题解析（x 键切换）

	quizDeadline  time.Time     // 当前题截止时间（每题倒计时）
	quizTimeLimit time.Duration // 每题限时（默认 60s）

	// 动画状态（spinner 帧 + cursor blink 帧，全局共享）
	spinnerFrame uint
	cursorBlink  uint

	// 结果
	score  int
	passed bool

	// 答案解析（复盘）
	reviewIdx       int  // 当前查看的题号（索引 m.questions）
	reviewOnlyWrong bool // 只看错题

	// 重测 / AI TEST 二级菜单
	retrySel    int
	aiTestSel   int
	aiTestMode  int // 0 = 菜单，1 = Web token 输入
	aiTestMsg   string
	redeemInput textinput.Model

	// 聊天室
	ChatHub   *chat.Hub
	sub       *chat.Subscription
	chatLog   []chat.Message
	chatInput textinput.Model

	// 视口滚动：body 区域从第几行开始绘制。所有 page 共用；
	// 每个 phase 进入时重置为 0。headerBar 永远在 row 0，statusLine
	// 永远在 row (termHeight - st)，中间 body 区域按 bodyScrollTop 裁剪。
	bodyScrollTop int

	// 🎴 Mint — GeoyuanCard 铸造视图
	mintView   PhaseMint
	menuCursor int // 主菜单当前选中项

	cardService *card.Service   // 只读服务（MyCards / NeighborMatch）
	walletMgr   *wallet.Manager // 用户独立钱包（mint 签名 + gas）

	// 🃏 MyCards / 邻居匹配
	myCardsCache    []card.Card
	myCardsErr      error
	myCardsLoading  bool
	myCardsSel      int // 当前选中的卡片索引（详情页入口）
	neighborCache   []card.Card
	neighborErr     error
	neighborLoading bool
	neighborK       int
	neighborH3      uint64
	showNeighbors   bool

	// 市场
	marketListings   []card.MarketListing
	marketErr        string
	marketLoading    bool
	marketListingSel int // 市场列表当前选中的 listing
	marketOffset     uint64
	marketCount      uint64

	// 挂售
	listCardCursor  int    // My Cards 里选卡挂售的 cursor
	listPriceWei    string // 用户输入的挂售价（wei 或 MATIC）
	listInputFocus  bool
	listInput       textinput.Model
	listCardLoading bool
	listCardErr     string
	listCardDone    bool

	// 🃏 卡片详情页（Market/MyCards/Discover 复用）
	cardDetail        card.Card
	cardDetailFrom    Phase // 从哪个页面进入，决定 Esc 返回目标 + 可用操作
	cardDetailListed  bool  // 该卡当前是否在挂售（Market 进入才为 true，显示 Buy）
	cardDetailOwner   *store.User
	cardDetailLoading bool // 异步加载完整卡信息中

	// 🌐 Discover 全网浏览
	discoverCards   []card.Card
	discoverErr     error
	discoverLoading bool
	discoverOffset  uint64
	discoverCount   uint64
	discoverSel     int

	// 👤 个人主页
	profileUser    *store.User
	profileCards   []card.Card
	profileErr     error
	profileLoading bool
	profileAddr    string
	profileSel     int

	// 状态
	Done   bool
	UserID int64
	Score  int
	Total  int
	Passed bool

	// 🧹 强制全量重绘：phase 变化或 step 变化时置 true，View() 输出清屏序列
	repaint bool

	// 🎨 终端 Unicode 能力降级：根据 $TERM / $LANG / 环境检测
	// true = 支持 emoji + 宽字符，false = 降级到 ASCII fallback
	unicodeOK bool
}

// New 构造 TUI Model
func New(s *store.Store, gen *questiongen.Generator, fp string, user *store.User, chatHub *chat.Hub, walletMgr *wallet.Manager, ip, host, geo string) Model {
	var svc *card.Service
	if walletMgr != nil {
		svc = walletMgr.Service()
	}
	m := Model{
		store:       s,
		generator:   gen,
		fp:          fp,
		user:        user,
		ChatHub:     chatHub,
		cardService: svc,
		walletMgr:   walletMgr,
		remoteIP:    ip,
		remoteHost:  host,
		geoLoc:      geo,
		termWidth:   80, // 默认 80 宽（SSH 终端常见值），WindowSizeMsg 到达后立即校正
		termHeight:  24,
	}
	switch {
	case user != nil:
		// 所有已绑定身份都先进入 Geoyuan 欢迎页。approved 只表示开发者团队
		// 准入状态，不再是使用地理元功能的前置条件。
		m.phase = PhaseWelcome
	default:
		// Field 0: Username (REQUIRED, 3-20 alnum/hyphen)
		ti1 := textinput.New()
		ti1.Placeholder = "3-20 位 · 字母 / 数字 / 连字符"
		ti1.CharLimit = 120 // 同时容纳 :redeem + 32 字符 token；用户名校验仍限 20
		ti1.Prompt = "> "
		ti1.Focus()
		m.nameInput = ti1

		// Field 1: Display Name (optional, 2-30)
		ti2 := textinput.New()
		ti2.Placeholder = "我们该怎么称呼你？"
		ti2.CharLimit = 30
		ti2.Prompt = "> "
		m.displayInput = ti2

		// Field 2: Tagline (optional, ≤80)
		ti3 := textinput.New()
		ti3.Placeholder = "一句话介绍你自己 / 你的项目"
		ti3.CharLimit = 80
		ti3.Prompt = "> "
		m.taglineInput = ti3

		m.langCursor = 1 // 默认 English
		m.registerStep = 0
		m.phase = PhaseRegister
	}
	// 检测终端 Unicode 能力（emoji + 宽字符）
	m.unicodeOK = detectUnicodeSupport()
	return m
}

// detectUnicodeSupport 检测当前终端是否支持 emoji + CJK 宽字符
// 设计：默认 true（现代终端都支持），只有明确检测到纯 ASCII 终端才降级。
// 原因：systemd 启动时 TERM 是空的（客户端 TERM 要 Bubble Tea Init 后才在 PTY 里），
// 默认 true 更安全——emoji 渲染不了最多显示空白，降级到 ASCII 反而丑。
func detectUnicodeSupport() bool {
	term := os.Getenv("TERM")
	lang := strings.ToLower(os.Getenv("LANG"))

	switch {
	case term == "linux":
		// 纯 Linux 控制台（Ctrl+Alt+F1-F6）→ 不支持 emoji
		return false
	case term == "dumb" || term == "fbterm":
		// dumb = 无能力，fbterm = Linux 中文控制台帧缓冲
		return false
	case strings.HasPrefix(lang, "c.") || strings.HasPrefix(lang, "posix"):
		// C locale 不支持 UTF-8
		return false
	default:
		// 所有 xterm-256color / screen-256color / tmux / wsl / Windows Terminal
		// / iTerm2 / GNOME Terminal / Konsole / macOS Terminal → 都支持
		return true
	}
}

// icon 根据 unicodeOK 返回 emoji 或 ASCII fallback
// 用法: m.icon("🎴", "[MINT]")
func (m Model) icon(emoji, ascii string) string {
	if m.unicodeOK {
		return emoji
	}
	return ascii
}

// SetTermSize 设置终端尺寸（首帧渲染前调用，保证 logo 按真实尺寸自适应）
func (m *Model) SetTermSize(w, h int) {
	if w > 0 {
		m.termWidth = w
	}
	if h > 0 {
		m.termHeight = h
	}
}

// Init 实现 tea.Model — 初始拿到终端尺寸 + 阶段启动命令
func (m Model) Init() tea.Cmd {
	// 先触发一个 WindowSizeMsg 来拿终端尺寸
	cmds := []tea.Cmd{tea.EnterAltScreen}

	switch m.phase {
	case PhaseRegister:
		cmds = append(cmds, textinput.Blink)
	case PhaseChat:
		cmds = append(cmds, textinput.Blink, receiveMsgs(m.sub))
	}
	// 全局 spinner + cursor blink tick（任何阶段都要）
	cmds = append(cmds, tickSpinner())
	return tea.Batch(cmds...)
}

// tickSpinner 全局动画 tick —— 60fps 足够视觉流畅
func tickSpinner() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(t time.Time) tea.Msg {
		return spinnerTickMsg{t}
	})
}

type spinnerTickMsg struct{ t time.Time }

// spinnerFrames 动画帧
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinner 返回当前帧 + 颜色（青蓝色）
func (m Model) spinner() string {
	frame := spinnerFrames[m.spinnerFrame%uint(len(spinnerFrames))]
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("45")). // 亮青蓝
		Bold(true).
		Render(frame)
}

// cursorMarker 返回闪烁的 "▶ " 当前选中标记
func (m Model) cursorMarker() string {
	// blink 周期 4 帧（480ms）：前 2 帧实心 ▶ ，后 2 帧半透明 ▷
	if m.cursorBlink%4 < 2 {
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color("226")). // 亮黄
			Bold(true).
			Render("▶ ")
	}
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("240")). // 暗灰（半透明感）
		Render("▷ ")
}

type (
	chatMsgWrapper struct{ Msg chat.Message }
	chatClosedMsg  struct{}
	welcomeDoneMsg struct{}
	mintResultMsg  struct {
		result *card.MintResult
		err    error
	}
	myCardsLoadedMsg struct {
		cards []card.Card
		err   error
	}
	neighborLoadedMsg struct {
		cards []card.Card
		err   error
	}
	marketLoadedMsg struct {
		listings []card.MarketListing
		count    uint64
		err      error
	}
	listCardDoneMsg struct {
		txHash string
		err    error
	}
	unlistDoneMsg struct {
		txHash string
		err    error
	}
	buyDoneMsg struct {
		txHash string
		err    error
	}
	quizLoadedMsg struct {
		questions []questions.Question
		err       error
		source    string // "BANK" 预生成题库 / "LOCAL" 内置 fallback
	}
	discoverLoadedMsg struct {
		cards []card.Card
		count uint64
		err   error
	}
	profileLoadedMsg struct {
		cards []card.Card
		err   error
	}
	cardDetailLoadedMsg struct {
		card card.Card
		err  error
	}
)

func receiveMsgs(sub *chat.Subscription) tea.Cmd {
	return func() tea.Msg {
		if sub == nil {
			return nil
		}
		msg, ok := <-sub.C
		if !ok {
			return chatClosedMsg{}
		}
		return chatMsgWrapper{Msg: msg}
	}
}

// Update 实现 tea.Model
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {

	// 🌀 动画 tick —— 每 120ms，**不清屏**（保持平滑 60fps 增量重绘）
	case spinnerTickMsg:
		m.repaint = false // 清掉上一次用户交互留下的清屏 flag
		m.spinnerFrame++
		m.cursorBlink++
		// 每题倒计时超时 → 自动跳到下一题（标记未答）
		if m.phase == PhaseQuiz && !m.quizDeadline.IsZero() && time.Now().After(m.quizDeadline) {
			m.timeoutAdvance()
		}
		// 每 tick 继续下一个（不中断）
		return m, tickSpinner()

	default:
		// 🧹 所有非动画 tick 的事件（键盘 / 鼠标 / phase 切换 / 异步完成 / 窗口 resize）
		// 都强制全量重绘 —— 彻底消灭 Bubble Tea AltScreen 增量重绘残影
		m.repaint = true
	}

	switch msg := msg.(type) {

	// 🧭 终端尺寸变化 — Bubble Tea 自动发
	case tea.WindowSizeMsg:
		m.termWidth = msg.Width
		m.termHeight = msg.Height
		m.clampScrollTop()
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case welcomeDoneMsg:
		if m.phase == PhaseWelcome {
			m.phase = PhaseMenu
			m.menuCursor = 0
			return m, nil
		}
	case chatMsgWrapper:
		if m.phase == PhaseChat {
			m.chatLog = append(m.chatLog, msg.Msg)
			return m, receiveMsgs(m.sub)
		}
	case chatClosedMsg:
		m.Done = true
		return m, tea.Quit
	case quizLoadedMsg:
		// ✅ AI 试题生成完成（异步）— 切 Quiz 阶段
		qs := msg.questions
		m.quizSource = msg.source
		if m.quizSource == "" {
			m.quizSource = "BANK"
		}
		if msg.err != nil || len(qs) == 0 {
			log.Printf("[tui] quizLoadedMsg fallback: %v", msg.err)
			qs = questions.All()
			m.quizSource = "LOCAL"
		}
		m.questions = qs
		m.answers = make([]int, len(qs))
		for i := range m.answers {
			m.answers[i] = -1
		}
		m.cursor = 0
		m.selected = 0
		m.resetQuizDeadline()
		m.phase = PhaseQuiz
		return m, nil
	case mintResultMsg:
		m.mintView = m.mintView.WithResult(msg.result, msg.err)
		return m, nil
	case myCardsLoadedMsg:
		m.myCardsCache = msg.cards
		m.myCardsErr = msg.err
		m.myCardsLoading = false
		return m, nil
	case neighborLoadedMsg:
		m.neighborCache = msg.cards
		m.neighborErr = msg.err
		m.neighborLoading = false
		return m, nil
	case marketLoadedMsg:
		m.marketListings = msg.listings
		m.marketCount = msg.count
		if msg.err != nil {
			m.marketErr = msg.err.Error()
		} else {
			m.marketErr = ""
		}
		m.marketLoading = false
		if m.marketListingSel >= len(m.marketListings) && len(m.marketListings) > 0 {
			m.marketListingSel = 0
		}
		return m, nil
	case listCardDoneMsg:
		m.listCardLoading = false
		if msg.err != nil {
			m.listCardErr = "挂售失败: " + msg.err.Error()
		} else {
			m.listCardErr = ""
			m.listCardDone = true
		}
		return m, nil
	case unlistDoneMsg:
		m.listCardLoading = false
		if msg.err != nil {
			m.listCardErr = "下架失败: " + msg.err.Error()
		} else {
			m.listCardDone = true
		}
		return m, nil
	case buyDoneMsg:
		m.marketLoading = false
		if msg.err != nil {
			m.marketErr = "购买失败: " + msg.err.Error()
		} else {
			m.marketErr = ""
			// 买完自动刷新并回到 Market
			m.marketOffset = 0
			m.marketListingSel = 0
			m.marketLoading = true
			m.phase = PhaseMarket
			return m, m.loadMarketCmd()
		}
		return m, nil
	case discoverLoadedMsg:
		m.discoverCards = msg.cards
		m.discoverCount = msg.count
		m.discoverErr = msg.err
		m.discoverLoading = false
		if m.discoverSel >= len(m.discoverCards) && len(m.discoverCards) > 0 {
			m.discoverSel = 0
		}
		return m, nil
	case profileLoadedMsg:
		m.profileCards = msg.cards
		m.profileErr = msg.err
		m.profileLoading = false
		return m, nil
	case cardDetailLoadedMsg:
		m.cardDetailLoading = false
		if msg.err == nil {
			m.cardDetail = msg.card
			m.cardDetailOwner = m.findUserByAddr(msg.card.Owner)
		}
		return m, nil
	}
	return m, nil
}

// handleMouse 处理鼠标事件。
// 配合 tea.WithMouseCellMotion：启用后滚轮由应用接管，终端不再滚动视口，
// 从根本上避免 AltScreen 下终端滚动与 Bubble Tea 增量重绘错位产生的残影。
//
// 支持的交互：
//   滚轮 ↑ / ↓     — 列表 cursor 移动 + 全局视口滚动（所有 phase）
//   左键点击        — Enter 语义（确认当前选中项 / 进入子页）
//   右键点击        — Esc 语义（返回上级 / 关闭弹窗）
//   中键点击        — 同 Esc
//
// 详细的鼠标坐标命中检测（点击"屏幕上某个具体字符"）需要 View() 返回帧后
// 做字符级坐标映射，对当前复杂多 header 布局投入产出比低，暂不实现。
func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {

	case tea.MouseWheelUp:
		switch m.phase {
		case PhaseRetry:
			if m.retrySel > 0 {
				m.retrySel--
			}
		case PhaseAITest:
			if m.aiTestMode == 0 && m.aiTestSel > 0 {
				m.aiTestSel--
			}
		case PhaseMenu:
			cols := menuCols(m.termWidth)
			if m.menuCursor >= cols {
				m.menuCursor -= cols
			} else {
				rows := (len(menuItems) + cols - 1) / cols
				m.menuCursor = m.menuCursor + (rows-1)*cols
				if m.menuCursor >= len(menuItems) {
					m.menuCursor = len(menuItems) - 1
				}
			}
		case PhaseQuiz:
			if m.cursor > 0 {
				m.cursor--
			}
		case PhaseChat:
			// 聊天滚轮向上 = 显示更多历史（不改变 scroll，chatLog 全量渲染）
			if m.bodyScrollTop > 0 {
				m.bodyScrollTop--
			}
		}
		m.bodyScrollUp()

	case tea.MouseWheelDown:
		switch m.phase {
		case PhaseRetry:
			if m.retrySel < 4 {
				m.retrySel++
			}
		case PhaseAITest:
			if m.aiTestMode == 0 && m.aiTestSel < 2 {
				m.aiTestSel++
			}
		case PhaseMenu:
			cols := menuCols(m.termWidth)
			if m.menuCursor+cols < len(menuItems) {
				m.menuCursor += cols
			} else {
				m.menuCursor = m.menuCursor % cols
			}
		case PhaseQuiz:
			if m.cursor < len(m.questions)-1 {
				m.cursor++
			}
		case PhaseChat:
			// 聊天滚轮向下 = 回到最新消息
			m.bodyScrollDown()
		}
		m.bodyScrollDown()

	case tea.MouseLeft, tea.MouseRelease:
		// 左键点击 = Enter — 确认当前选中项 / 进入子页
		// 只消费左键按下（MouseLeft），Release 重复触发会重复 Enter
		if msg.Type == tea.MouseRelease && msg.Button != tea.MouseButtonLeft {
			return m, nil
		}
		return m.handleMouseLeftClick()

	case tea.MouseRight:
		// 右键点击 = Esc — 返回上级 / 关闭弹窗
		return m.handleMouseRightClick()
	}
	return m, nil
}

// handleMouseLeftClick 左键点击 = Enter 语义
func (m Model) handleMouseLeftClick() (tea.Model, tea.Cmd) {
	// 用 handleKey 复用已有的 Enter 逻辑
	return m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
}

// handleMouseRightClick 右键点击 = Esc 语义
func (m Model) handleMouseRightClick() (tea.Model, tea.Cmd) {
	return m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
}

// bodyScrollUp / bodyScrollDown 驱动视口滚动；只有当 body 区域实际
// 超预算时才生效，正常大小的页面会自动 clamp 回 0。
func (m *Model) bodyScrollUp() {
	if m.bodyScrollTop > 0 {
		m.bodyScrollTop--
	}
}
func (m *Model) bodyScrollDown() {
	rawLines := strings.Split(strings.TrimRight(m.fullBodyLines(), "\n"), "\n")
	h := countLines(ansi.Strip(m.activeHeaderBar()))
	st := countLines(ansi.Strip(m.statusLine()))
	bodyBudget := m.termHeight - h - st
	if bodyBudget <= 0 {
		return
	}
	if len(rawLines)-h-st > bodyBudget {
		maxScroll := len(rawLines) - h - st - bodyBudget
		if m.bodyScrollTop < maxScroll {
			m.bodyScrollTop++
		}
	}
}

// fullBodyLines 返回"当前 phase 在无裁剪时"的完整帧，供滚动计算使用。
// 返回空字符串时表示该 phase 不需要滚动（body 区域永远 ≤ bodyBudget）。
func (m Model) fullBodyLines() string {
	switch m.phase {
	case PhaseMenu, PhaseAITest, PhaseIdentity, PhaseRetry:
		// 这些 phase 可能超预算，需要完整帧来计算可滚动范围
	default:
		return ""
	}
	if m.user == nil {
		return "" // 没有 user 时 view 会 panic
	}
	switch m.phase {
	case PhaseMenu:
		return m.viewMenu()
	case PhaseAITest:
		return m.viewAITest()
	case PhaseIdentity:
		return m.viewIdentity()
	case PhaseRetry:
		return m.viewRetry()
	}
	return ""
}

// clampScrollTop 在 phase 切换或 window resize 时重置视口位置。
func (m *Model) clampScrollTop() {
	m.bodyScrollTop = 0
}

// clampBodyScroll 把 bodyScrollTop clamp 到合法区间 [0, maxScroll]。
func (m *Model) clampBodyScroll() {
	if m.bodyScrollTop < 0 {
		m.bodyScrollTop = 0
		return
	}
	rawLines := strings.Split(strings.TrimRight(m.fullBodyLines(), "\n"), "\n")
	h := countLines(ansi.Strip(m.activeHeaderBar()))
	st := countLines(ansi.Strip(m.statusLine()))
	budget := m.termHeight - h - st
	if budget <= 0 || len(rawLines) <= h+st+budget {
		m.bodyScrollTop = 0
		return
	}
	maxScroll := len(rawLines) - h - st - budget
	if m.bodyScrollTop > maxScroll {
		m.bodyScrollTop = maxScroll
	}
}

// handleKey 分发键盘事件到对应阶段
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		m.cleanupChat()
		m.Done = true
		return m, tea.Quit
	}

	// ═══ 视口滚动全局拦截 ═══
	switch msg.Type {
	case tea.KeyPgDown:
		m.bodyScrollTop += 5
		m.clampBodyScroll()
	case tea.KeyPgUp:
		m.bodyScrollTop -= 5
		m.clampBodyScroll()
	case tea.KeyHome:
		m.bodyScrollTop = 0
	case tea.KeyEnd:
		rawLines := strings.Split(strings.TrimRight(m.fullBodyLines(), "\n"), "\n")
		h := countLines(ansi.Strip(m.activeHeaderBar()))
		st := countLines(ansi.Strip(m.statusLine()))
		budget := m.termHeight - h - st
		if len(rawLines)-h-st > budget {
			m.bodyScrollTop = len(rawLines) - h - st - budget
		}
	}

	// ═══ 全局拦截 ═══
	switch msg.String() {
	case "?", "/":
		// 任何 Phase 都可以弹帮助（除了 QuitConfirm/Help 自己）
		if m.phase != PhaseQuitConfirm && m.phase != PhaseHelp {
			m.prevPhase = m.phase
			m.phase = PhaseHelp
			// 🛑 Blur textinput — 避免 help 浮层里光标泄漏
			m.nameInput.Blur()
			m.displayInput.Blur()
			m.taglineInput.Blur()
			if m.chatInput.Focused() {
				m.chatInput.Blur()
			}
			return m, nil
		}
	case "escape", "esc":
		if m.phase == PhaseAITest {
			if m.aiTestMode == 1 {
				m.aiTestMode = 0
				m.aiTestMsg = ""
				m.redeemInput.Blur()
			} else {
				m.phase = PhaseMenu
				m.aiTestMsg = ""
			}
			return m, nil
		}
		if m.phase == PhaseIdentity {
			m.phase = PhaseMenu
			return m, nil
		}
		// 顶层页面：Esc → QuitConfirm（防误退出整个程序）
		// 注意：PhaseResult/PhaseReview/PhaseChat/PhaseListCard/PhaseQuiz 等有自己的"返回上一级"逻辑，
		// 不在此处拦截——让下面各自的 update* 处理
		switch m.phase {
		case PhaseRegister, PhaseQuizLoading,
			PhaseWelcome, PhaseRetry, PhaseMenu:
			m.prevPhase = m.phase
			m.phase = PhaseQuitConfirm
			// 🛑 Blur 所有 textinput — 不然 QuitConfirm modal 里会冒出闪烁光标
			m.nameInput.Blur()
			m.displayInput.Blur()
			m.taglineInput.Blur()
			if m.chatInput.Focused() {
				m.chatInput.Blur()
			}
			return m, nil
		}
		// PhaseMyCards / PhaseMarket / PhaseListCard / PhaseChat / PhaseMint / PhaseQuitConfirm / PhaseHelp
		// 让它们自己的 update 处理（Esc 返回上级或关闭弹窗）
	}

	// ═══ 分发到各阶段 ═══
	switch m.phase {
	case PhaseRegister:
		return m.updateRegister(msg)
	case PhaseQuizLoading:
		// Loading 阶段忽略所有按键（除了已被全局 Esc 拦截的）
		return m, nil
	case PhaseQuiz:
		return m.updateQuiz(msg)
	case PhaseResult:
		switch msg.String() {
		case "enter", "escape", "esc", "backspace":
			m.phase = PhaseMenu
			m.menuCursor = 0
			return m, nil
		case "r", "tab":
			m.reviewIdx = 0
			m.reviewOnlyWrong = false
			m.phase = PhaseReview
			return m, nil
		}
	case PhaseReview:
		return m.updateReview(msg)
	case PhaseWelcome:
		if msg.String() == "enter" {
			m.phase = PhaseMenu
			m.menuCursor = 0
			return m, nil
		}
	case PhaseRetry:
		return m.updateRetry(msg)
	case PhaseAITest:
		return m.updateAITest(msg)
	case PhaseIdentity:
		if msg.String() == "enter" || msg.String() == " " || msg.String() == "q" {
			m.phase = PhaseMenu
		}
		return m, nil
	case PhaseMenu:
		return m.updateMenu(msg)
	case PhaseMintCard:
		return m.updateMint(msg)
	case PhaseMyCards:
		return m.updateMyCards(msg)
	case PhaseMarket:
		return m.updateMarket(msg)
	case PhaseListCard:
		return m.updateListCard(msg)
	case PhaseCardDetail:
		return m.updateCardDetail(msg)
	case PhaseDiscover:
		return m.updateDiscover(msg)
	case PhaseProfile:
		return m.updateProfile(msg)
	case PhaseChat:
		return m.updateChat(msg)
	case PhaseQuitConfirm:
		return m.updateQuitConfirm(msg)
	case PhaseHelp:
		return m.updateHelp(msg)
	}
	return m, nil
}

// countLines 统计字符串的可见行数（忽略首尾空行，ANSI 不影响换行）。
func countLines(s string) int {
	t := strings.TrimRight(s, "\n")
	if t == "" {
		return 0
	}
	return strings.Count(t, "\n") + 1
}

// viewportCropBody 将完整帧拆成 header / body / status 三段，body 区域
// 按 bodyScrollTop 裁剪到 bodyBudget 行，保证总高永远 ≤ termHeight。
// headerBar 永远在 row 0，statusLine 永远在 row termHeight-1。
// 这是 AltScreen 下避免滚屏 + 差分重绘错位的核心：帧高永远不溢出。
func (m Model) viewportCropBody(full string) string {
	if m.termHeight <= 0 {
		return full
	}
	rawLines := strings.Split(strings.TrimRight(full, "\n"), "\n")

	// 横向溢出保护：先把每行截断到 termWidth。
	// 根因：lipgloss 的 Border + Padding 后，某些卡片行可能超宽，
	// 触发终端自动换行 → 多一行 → AltScreen 滚屏 → 残影。
	for i, ln := range rawLines {
		if w := ansi.StringWidth(ln); w > m.termWidth {
			rawLines[i] = ansi.Truncate(ln, m.termWidth-1, "…")
		}
	}

	hdr := m.activeHeaderBar()
	h := countLines(ansi.Strip(hdr))
	st := countLines(ansi.Strip(m.statusLine()))

	// 极端矮屏兜底：header + status 放不下，只保留顶部 termHeight 行
	if h+st >= m.termHeight {
		return strings.Join(rawLines[:m.termHeight], "\n")
	}

	bodyBudget := m.termHeight - h - st
	bodyStart := h
	bodyEnd := len(rawLines) - st
	if bodyEnd <= bodyStart {
		if len(rawLines) > m.termHeight {
			rawLines = rawLines[:m.termHeight]
		}
		return strings.Join(rawLines, "\n")
	}
	bodyLines := rawLines[bodyStart:bodyEnd]

	// 第一步：压缩 body 区域的连续空行（保留单行空行做呼吸），
	// 让更多正文能塞进 bodyBudget；这一步不会让内容变少，
	// 只是去掉装饰性空行（与之前 fitToTermHeight 的策略一致）。
	bodyLines = collapseBodyBlankLines(bodyLines)

	// 如果压缩后 body 已经 ≤ bodyBudget，直接返回 header+body+status
	if len(bodyLines) <= bodyBudget && h+len(bodyLines)+st <= m.termHeight {
		result := make([]string, 0, m.termHeight)
		result = append(result, rawLines[:h]...)
		result = append(result, bodyLines...)
		result = append(result, rawLines[len(rawLines)-st:]...)
		return strings.Join(result, "\n")
	}

	// clamp bodyScrollTop
	bt := m.bodyScrollTop
	if bt < 0 {
		bt = 0
	}
	maxScroll := 0
	if len(bodyLines) > bodyBudget {
		maxScroll = len(bodyLines) - bodyBudget
	}
	if bt > maxScroll {
		bt = maxScroll
	}

	var croppedBody []string
	if len(bodyLines) <= bodyBudget {
		croppedBody = bodyLines
	} else {
		croppedBody = bodyLines[bt : bt+bodyBudget]
		// 滚动指示器放在 body 区最后一行（覆盖末尾）
		indicator := buildScrollIndicator(bt, len(bodyLines), bodyBudget)
		if indicator != "" {
			last := croppedBody[len(croppedBody)-1]
			croppedBody[len(croppedBody)-1] = last + indicator
		}
	}

	result := make([]string, 0, m.termHeight)
	result = append(result, rawLines[:h]...)
	result = append(result, croppedBody...)
	result = append(result, rawLines[len(rawLines)-st:]...)

	if len(result) > m.termHeight {
		result = result[:m.termHeight]
	}
	// 最终横向兜底：任何步骤（scroll indicator append、lipgloss Border 等）
	// 引入的超宽行在此统一截断，保证终端不会自动换行 → 不会滚屏。
	for i, ln := range result {
		if w := ansi.StringWidth(ln); w > m.termWidth {
			result[i] = ansi.Truncate(ln, m.termWidth-1, "…")
		}
	}
	return strings.Join(result, "\n")
}

// collapseBodyBlankLines 压缩 body 区域的连续空行：连续 2+ 个空行压成 1 个。
// 这是 fitToTermHeight 空行压缩步骤的延续，只针对 body 区域，不碰 header/status。
func collapseBodyBlankLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		if strings.TrimSpace(ansi.Strip(ln)) == "" {
			if len(out) > 0 && strings.TrimSpace(ansi.Strip(out[len(out)-1])) == "" {
				continue // 连续空行中的第二行，跳过
			}
		}
		out = append(out, ln)
	}
	return out
}

func buildScrollIndicator(top, total, budget int) string {
	if total <= budget {
		return ""
	}
	var arrow string
	switch {
	case top == 0:
		arrow = "\x1b[90m  ↓ 向下滚动\x1b[0m"
	case top < total-budget:
		arrow = "\x1b[90m  ↑  ↓  \x1b[0m"
	default:
		arrow = "\x1b[90m  ↑ 已到底\x1b[0m"
	}
	return arrow
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// activeHeaderBar 返回当前 phase 实际使用的头部，供高度预算精确保留。
func (m Model) activeHeaderBar() string {
	switch m.phase {
	case PhaseQuiz, PhaseResult, PhaseReview:
		return m.compactHeaderBar()
	default:
		return m.headerBar()
	}
}

// View 实现 tea.Model
func (m Model) View() string {
	var v string
	switch m.phase {
	case PhaseRegister:
		v = m.viewRegister()
	case PhaseQuizLoading:
		v = m.viewQuizLoading()
	case PhaseQuiz:
		v = m.viewQuiz()
	case PhaseResult:
		v = m.viewResult()
	case PhaseReview:
		v = m.viewReview()
	case PhaseWelcome:
		v = m.viewWelcome()
	case PhaseRetry:
		v = m.viewRetry()
	case PhaseAITest:
		v = m.viewAITest()
	case PhaseIdentity:
		v = m.viewIdentity()
	case PhaseMenu:
		v = m.viewMenu()
	case PhaseMintCard:
		// PhaseMint.View() 自带标题行 "🎴 Mint a Geoyuan Card" — 剥掉让 headerBar 做标题
		mintBody := m.mintView.View(m.termWidth, m.termHeight, m.geoLoc)
		if idx := strings.Index(mintBody, "\n\n"); idx > 0 {
			mintBody = mintBody[idx+2:] // 去掉 "🎴 Mint a Geoyuan Card\n\n"
		}
		v = m.headerBar() + mintBody + m.statusLine()
	case PhaseMyCards:
		v = m.viewMyCards()
	case PhaseMarket:
		v = m.viewMarket()
	case PhaseListCard:
		v = m.viewListCard()
	case PhaseCardDetail:
		v = m.viewCardDetail()
	case PhaseDiscover:
		v = m.viewDiscover()
	case PhaseProfile:
		v = m.viewProfile()
	case PhaseChat:
		v = m.viewChat()
	case PhaseQuitConfirm:
		// 半透明遮罩 + 确认框
		v = m.viewQuitConfirm()
	case PhaseHelp:
		// 先渲染底层页面，再叠加帮助框
		v = m.viewHelpOverlay()
	}

	cropped := m.viewportCropBody(v)

	// ─── 关键修复：phase 变化时强制全量重绘 ────────────────────────────────
	// Bubble Tea AltScreen 用增量重绘（只写变化的行）。phase 切换或 step 前进
	// 时，新旧帧行数差异较大，上一帧残留会留在终端缓冲里（如截图里 status line
	// 重复 2 次）。
	// 修复：repaint 标记为 true 时，输出 \x1b[2J\x1b[H（清整个屏幕 + 光标回原点）。
	// 这比 padding hack 彻底——从根上清掉所有残留。
	if m.repaint {
		cropped = "\x1b[2J\x1b[H" + cropped
	}

	return cropped
}

// cleanupChat 清理
func (m *Model) cleanupChat() {
	if m.ChatHub != nil && m.sub != nil {
		m.ChatHub.Leave(m.sub)
		m.sub = nil
	}
}

// enterChat 进入聊天室
func (m *Model) enterChat() {
	if m.ChatHub != nil && m.user != nil {
		m.sub = m.ChatHub.Join(m.user.ID, m.user.Username)
		m.phase = PhaseChat
		m.chatLog = nil
		ti := textinput.New()
		ti.Prompt = "> "
		ti.CharLimit = 200
		ti.Placeholder = "输入消息 · /w <user> <msg> 私聊 · :help 命令列表"
		ti.Focus()
		m.chatInput = ti
	}
}

// ═══════════════════════════════════════════════
//
//	🏗️  Header Bar (所有页面共享)
//
// ═══════════════════════════════════════════════
// breadcrumb 返回当前导航路径（供 headerBar 展示）
func (m Model) breadcrumb() string {
	switch m.phase {
	case PhaseWelcome:
		return "  首页  →  欢迎回来"
	case PhaseMenu:
		return "  首页"
	case PhaseAITest:
		return "  首页  →  开发者 AI TEST"
	case PhaseIdentity:
		return "  首页  →  身份与连接"
	case PhaseMintCard:
		return "  首页  →  铸造卡片"
	case PhaseMyCards:
		if m.showNeighbors {
			return "  首页  →  我的卡片  →  邻居"
		}
		return "  首页  →  我的卡片"
	case PhaseMarket:
		return "  首页  →  市场"
	case PhaseListCard:
		return "  首页  →  我的卡片  →  挂售"
	case PhaseChat:
		return "  首页  →  聊天室"
	case PhaseQuiz:
		return "  首页  →  答题"
	case PhaseResult:
		return "  首页  →  结果"
	case PhaseReview:
		return "  首页  →  结果  →  答案解析"
	}
	return "  首页"
}

func shortWalletAddr(addr string) string {
	if len(addr) <= 10 {
		return ""
	}
	return addr[:6] + "…" + addr[len(addr)-4:]
}

// statusLine renders the shared footer — wallet · chain · phase badge · keys.
// 使用 bubbles/help 生成可视化快捷键条，按 Phase 动态切换。
func (m Model) statusLine() string {
	termWidth := m.termWidth
	if termWidth <= 0 {
		termWidth = 80
	}
	safeW := termWidth - 1
	if safeW < 1 {
		safeW = 1
	}

	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	green := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted).Faint(true)

	wallet := ""
	if m.user != nil {
		if addr := shortWalletAddr(m.userWalletAddr()); addr != "" {
			wallet = cyan.Render("🔑 " + addr)
		}
	}
	chain := dim.Render("○ 离线")
	if m.chainReady() {
		chain = green.Render("✅ Amoy")
	}

	km := phaseKeyMap(m.phase)
	// bubbles/help 的 ShortHelp 渲染 — 自动按 safeW 宽/窄两档自适应
	helpModel.Width = safeW
	helpKeys := helpModel.View(km)

	phase := phaseBadge(m.phase)
	compactPhase := compactPhaseBadge(m.phase)
	variants := []struct {
		phase      string
		showWallet bool
		showChain  bool
		keys       string
	}{
		{phase, true, true, helpKeys},
		{phase, true, true, "? 帮助 · Esc 返回"},
		{phase, false, true, "? 帮助 · Esc"},
		{phase, false, false, "? Esc"},
		{compactPhase, false, true, "? Esc"},
		{compactPhase, false, false, "Esc"},
	}
	for _, variant := range variants {
		parts := []string{gold.Render("◆"), variant.phase}
		if variant.showWallet && wallet != "" {
			parts = append(parts, wallet)
		}
		if variant.showChain {
			parts = append(parts, chain)
		}
		parts = append(parts, dim.Render(variant.keys))
		line := strings.Join(parts, dim.Render(" · "))
		if displayWidth(line) <= safeW {
			return "\n" + line + "\n"
		}
	}
	return "\n" + truncateHeaderText(gold.Render("◆ "+compactPhase), safeW) + "\n"
}

// ── bubbles/help 快捷键条单例 + Phase 绑定 ──

var helpModel = help.New()

// geoyuanKeyMap 实现 help.KeyMap，ShortHelp 返回单排快捷键。
type geoyuanKeyMap struct {
	shortHelp []key.Binding
}

func (k geoyuanKeyMap) ShortHelp() []key.Binding  { return k.shortHelp }
func (k geoyuanKeyMap) FullHelp() [][]key.Binding { return nil }

// h 是 key.NewBinding(key.WithKeys(kStr), key.WithHelp(kStr, desc)) 的简写
// key.Binding 默认 Enabled=false — 必须设 WithKeys 才会被 help.View 渲染
func h(kStr, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(kStr), key.WithHelp(kStr, desc))
}

// phaseKeyMap 返回指定 Phase 下的快捷键集合。
// Top 5 高频场景给完整 bind，其他场景 fallback 最小集。
func phaseKeyMap(p Phase) geoyuanKeyMap {
	switch p {
	case PhaseRegister:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("↑↓", "字段切换"), h("Enter", "下一项"), h("Esc", "返回"),
		}}
	case PhaseQuiz:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("1-4", "选答案"), h("Enter", "提交"), h("Esc", "跳过"),
		}}
	case PhaseWelcome, PhaseRetry:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("Enter", "开始"), h("↑↓", "选项"), h("?", "帮助"), h("Esc", "退出"),
		}}
	case PhaseAITest:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("↑↓", "选择"), h("Enter", "确认"), h("Esc", "返回"), h("?", "帮助"),
		}}
	case PhaseIdentity:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("Enter", "返回"), h("Esc", "返回主菜单"), h("?", "帮助"),
		}}
	case PhaseMenu:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("↑↓", "选择"), h("Enter", "进入"), h("?", "帮助"), h("Esc", "返回"),
		}}
	case PhaseChat:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("Enter", "发送"), h("Shift+Tab", "私聊"), h("↑↓", "翻消息"), h("Esc", "退出"),
		}}
	case PhaseMintCard:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("Enter", "输入"), h("Tab", "下一个字段"), h("Esc", "取消"),
		}}
	case PhaseMyCards, PhaseMarket, PhaseDiscover:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("↑↓", "选择"), h("Enter", "详情"), h("r", "刷新"), h("Esc", "返回"),
		}}
	case PhaseCardDetail:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("l", "挂售"), h("b", "购买"), h("Esc", "返回"),
		}}
	case PhaseHelp:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("Esc", "关闭"),
		}}
	default:
		return geoyuanKeyMap{shortHelp: []key.Binding{
			h("?", "帮助"), h("Esc", "返回"),
		}}
	}
}

func compactPhaseBadge(p Phase) string {
	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	switch p {
	case PhaseRegister:
		return gold.Render("注册")
	case PhaseQuizLoading:
		return gold.Render("加载")
	case PhaseQuiz:
		return gold.Render("答题")
	case PhaseResult:
		return gold.Render("结果")
	case PhaseReview:
		return gold.Render("解析")
	case PhaseWelcome:
		return gold.Render("首页")
	case PhaseRetry:
		return gold.Render("重试")
	case PhaseMenu:
		return gold.Render("主菜单")
	case PhaseMintCard:
		return gold.Render("铸造")
	case PhaseMyCards:
		return gold.Render("卡片")
	case PhaseMarket:
		return gold.Render("市场")
	case PhaseListCard:
		return gold.Render("挂售")
	case PhaseChat:
		return gold.Render("聊天")
	case PhaseQuitConfirm:
		return gold.Render("退出")
	case PhaseHelp:
		return gold.Render("帮助")
	default:
		return gold.Render("首页")
	}
}

// phaseBadge 把 Phase 转成简短徽章文本
func phaseBadge(p Phase) string {
	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	switch p {
	case PhaseRegister:
		return gold.Render("📝 注册")
	case PhaseQuizLoading:
		return gold.Render("⏳ 加载中")
	case PhaseQuiz:
		return gold.Render("🧠 答题")
	case PhaseResult:
		return gold.Render("🏁 结果")
	case PhaseReview:
		return gold.Render("📖 解析")
	case PhaseWelcome:
		return gold.Render("👋 欢迎")
	case PhaseRetry:
		return gold.Render("🔁 重试")
	case PhaseMenu:
		return gold.Render("🏠 主菜单")
	case PhaseMintCard:
		return gold.Render("🎴 铸造")
	case PhaseMyCards:
		return gold.Render("🃏 我的卡片")
	case PhaseMarket:
		return gold.Render("🛒 市场")
	case PhaseListCard:
		return gold.Render("📋 挂售")
	case PhaseChat:
		return gold.Render("💬 聊天室")
	case PhaseQuitConfirm:
		return gold.Render("⚠ 退出?")
	case PhaseHelp:
		return gold.Render("❓ 帮助")
	}
	return gold.Render("首页")
}

// headerBar renders a complete responsive logo above a single-cell-safe navigation line.
func (m Model) headerBar() string {
	termWidth := m.termWidth
	if termWidth <= 0 {
		termWidth = 80
	}
	safeW := termWidth - 1
	if safeW < 1 {
		safeW = 1
	}

	var b strings.Builder
	// 自适应头部高度（品牌优先级：实心方块 logo 是默认视觉锚点，不得轻易砍掉）：
	//   - termHeight >= 28：完整 masthead（顶栏 + 空行 + 5 行 █ logo + slogan + meta）= 9 行
	//   - 24 <= h < 28：保留 5 行 █ logo + meta，省略顶栏、间距行和 slogan（约 6 行）
	//   - h < 24：退化为 1 行 GEOYUAN + meta，优先给正文留空间
	// 尾部面包屑导航另占 1 行。fitToTermHeight 会兜住任何残余溢出。
	switch {
	case m.termHeight > 0 && m.termHeight < 24:
		b.WriteString(renderCompactLogo(safeW))
		b.WriteString(m.renderHeaderMeta(safeW))
	case m.termHeight > 0 && m.termHeight < 28:
		b.WriteString(renderKleinGlowLogo(safeW))
		b.WriteString(m.renderHeaderMeta(safeW))
	default:
		masthead := renderMasthead(safeW)
		b.WriteString(masthead)
		// 极窄宽度下 renderMasthead 的 narrow 分支可能不含 meta，补一次品牌行。
		if !strings.Contains(ansi.Strip(masthead), "geoyuan.com") {
			b.WriteString(m.renderHeaderMeta(safeW))
		}
	}
	b.WriteString("\x1b[0m")

	left := " \x1b[1;34mgeoyuan\x1b[0m  \x1b[1;34m" + strings.TrimLeft(m.breadcrumb(), " ") + "\x1b[0m"
	esc := "\x1b[90mEsc\x1b[0m"
	right := esc
	if info := m.userInfoShort(); info != "" {
		right = info + "  " + esc
	}

	leftW := displayWidth(left)
	rightW := displayWidth(right)
	if leftW+rightW+2 > safeW {
		right = esc
		rightW = displayWidth(right)
	}

	switch {
	case leftW+rightW+2 <= safeW:
		padding := safeW - leftW - rightW - 2
		b.WriteString(left)
		b.WriteString(strings.Repeat(" ", padding))
		b.WriteString(right)
	case rightW+2 <= safeW:
		left = truncateHeaderText(left, safeW-rightW-2)
		b.WriteString(left)
		b.WriteString("  ")
		b.WriteString(right)
	default:
		b.WriteString(truncateHeaderText(left, safeW))
	}
	b.WriteString("\n") // 单空行分隔（原 \n\n 多占 1 行，加剧短屏溢出）
	return b.String()
}

// renderHeaderMeta 渲染 geoyuan.com · © year · version · date 品牌元信息行，
// 窄终端按显示宽度截断，保证不换行。
func (m Model) renderHeaderMeta(safeW int) string {
	meta := buildMetaLine()
	if displayWidth(meta) > safeW {
		meta = truncateHeaderText(meta, safeW)
	}
	return lipgloss.NewStyle().Foreground(cMuted).Render(meta) + "\n"
}

// compactHeaderBar 紧凑头部：答题/结果/复盘等内容页使用，
// 单行迷你 logo + 面包屑 + 用户信息，节省垂直空间避免在短终端上溢出滚动。
func (m Model) compactHeaderBar() string {
	termWidth := m.termWidth
	if termWidth <= 0 {
		termWidth = 80
	}
	safeW := termWidth - 1
	if safeW < 1 {
		safeW = 1
	}

	left := " \x1b[1;35m◆ GEOYUAN\x1b[0m " + strings.TrimLeft(m.breadcrumb(), " ")
	esc := "\x1b[90mEsc\x1b[0m"
	right := esc
	if info := m.userInfoShort(); info != "" {
		right = info + "  " + esc
	}

	leftW := displayWidth(left)
	rightW := displayWidth(right)

	var b strings.Builder
	b.WriteString("\n") // 顶部留一个空行
	switch {
	case leftW+rightW+2 <= safeW:
		b.WriteString(left)
		b.WriteString(strings.Repeat(" ", safeW-leftW-rightW-2))
		b.WriteString(right)
	case rightW+2 <= safeW:
		b.WriteString(truncateHeaderText(left, safeW-rightW-2))
		b.WriteString("  ")
		b.WriteString(right)
	default:
		b.WriteString(truncateHeaderText(left, safeW))
	}
	b.WriteString("\n\n")
	return b.String()
}

func truncateHeaderText(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if displayWidth(s) <= width {
		return s
	}
	tail := ""
	if width >= 4 {
		tail = "…"
	}
	return ansi.Truncate(s, width, tail)
}

// hintBar 底部统一导航提示（所有 View 共用）
func hintBar(keys ...string) string {
	if len(keys) == 0 {
		return ""
	}
	return "\n" + lipgloss.NewStyle().Foreground(cMuted).Render(
		strings.Join(keys, "   ·   ")) + "\n"
}

func (m Model) userInfoString() string {
	var parts []string

	if m.user != nil {
		parts = append(parts, styleChatSelfR.Render("👤 "+m.user.Username))
	}

	if m.remoteIP != "" {
		ip := m.remoteIP
		if len(ip) > 16 {
			ip = ip[:16] + ".."
		}
		parts = append(parts, styleHint.Render("📍 "+ip))
	}

	if m.remoteHost != "" && m.remoteHost != m.remoteIP {
		host := m.remoteHost
		if len(host) > 20 {
			host = host[:20] + ".."
		}
		parts = append(parts, styleHint.Render("🕸 "+host))
	}

	if m.ChatHub != nil {
		count := m.ChatHub.Count()
		if count > 0 {
			parts = append(parts, styleOnlineChip.Render(fmt.Sprintf("● %d 在线", count)))
		}
	}

	return strings.Join(parts, "  ")
}

// userInfoShort 顶栏用 — 全 ASCII 短格式（避免 emoji 宽度陷阱导致折行）
func (m Model) userInfoShort() string {
	var parts []string
	if m.user != nil {
		parts = append(parts, m.user.Username)
	}
	if m.remoteIP != "" {
		ip := m.remoteIP
		if len(ip) > 11 {
			ip = ip[:11] + ".."
		}
		parts = append(parts, ip)
	}
	if m.ChatHub != nil {
		count := m.ChatHub.Count()
		if count > 0 {
			parts = append(parts, fmt.Sprintf("%d chat", count))
		}
	}
	return strings.Join(parts, " - ")
}

//	📝 注册向导 — 4 字段同卡展示
//
// ═══════════════════════════════════════════════
func (m Model) viewRegister() string {
	var b strings.Builder

	// headerBar 已带三层 fallback logo + 紧凑单行 header + 全宽分隔线
	b.WriteString(m.headerBar())
	// ═══ 颜色 / 样式 ═══
	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted).Faint(true)
	green := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	red := lipgloss.NewStyle().Foreground(cNeonRed).Bold(true)

	// 卡片宽度自适应（max 72 或 termWidth-6）
	cardWidth := adaptiveCardWidth(m.termWidth)

	// ═══ 进度 header ═══
	var content strings.Builder
	content.WriteString(gold.Render("  📝  创建你的 GEOYUAN ID") + "\n\n")

	// 🧠 Switch User 警告 — 同 fp 重新注册会替换旧账号
	if m.fp != "" {
		if oldUser, _ := m.store.GetUserByFingerprint(m.fp); oldUser != nil {
			content.WriteString(red.Render("  ⚠  你的 SSH 密钥已绑定账号 '"+oldUser.Username+"'") + "\n")
			content.WriteString(dim.Render("     注册新用户名会替换该账号（答题记录重置）。按 Esc 返回保留原账号") + "\n\n")
		}
	}

	// Step hint（当前步骤标题）
	stepTitles := []string{
		"用户名（必填）",
		"显示名（可选）",
		"签名 / 简介（可选）",
		"语言",
	}
	stepDescs := []string{
		"3-20 字 · 字母 / 数字 / 连字符",
		"我们该怎么称呼你？",
		"一句话介绍你自己 / 你的项目",
		"选择你的首选语言",
	}
	content.WriteString(cyan.Render(fmt.Sprintf("  ◆ 第 %d/4 步  ·  %s", m.registerStep+1, stepTitles[m.registerStep])) + "\n")
	content.WriteString(dim.Render("     "+stepDescs[m.registerStep]) + "\n\n")

	// ═══ 字段 0: Username ═══
	content.WriteString(m.renderFieldRow(
		"  用户名",             // label
		m.nameInput.Value(), // value
		0,                   // step index
		true,                // required
		nil,                 // custom validator (nil = 默认)
	))
	content.WriteString("\n")

	// ═══ 字段 1: Display Name ═══
	content.WriteString(m.renderFieldRow(
		"  显示名",
		m.displayInput.Value(),
		1,
		false, // optional
		nil,
	))
	content.WriteString("\n")

	// ═══ 字段 2: Tagline ═══
	content.WriteString(m.renderFieldRow(
		"  签名 / 简介",
		m.taglineInput.Value(),
		2,
		false,
		nil,
	))
	content.WriteString("\n")

	// ═══ 字段 3: Language ═══（无 flag emoji，终端兼容性更好）
	zhSel := "[ 中文 ]"
	enSel := "[ English ]"
	langRow := "  语言    "
	if m.registerStep == 3 {
		if m.langCursor == 0 {
			langRow += cyan.Render("▶ "+zhSel) + "   " + dim.Render("  "+enSel)
		} else {
			langRow += dim.Render("  "+zhSel) + "   " + cyan.Render("▶ "+enSel)
		}
		langRow += "   " + dim.Render("← → 选择")
	} else {
		if m.langCursor == 0 {
			langRow += green.Render(zhSel) + "   " + dim.Render(enSel)
		} else {
			langRow += dim.Render(zhSel) + "   " + green.Render(enSel)
		}
		langRow += "   " + green.Render("✅ 已选")
	}
	content.WriteString(langRow)
	content.WriteString("\n\n")

	// ═══ 错误提示 ═══
	if m.inputErr != "" {
		content.WriteString("  " + red.Render("✗  "+m.inputErr) + "\n\n")
	}

	// 🎯 当前操作提示（醒目，告诉用户下一步做什么）
	var action string
	switch m.registerStep {
	case 0:
		action = "输入用户名 → 按 Enter 进入下一步"
	case 1:
		action = "输入显示名（可留空）→ 按 Enter 进入下一步"
	case 2:
		action = "输入简介（可留空）→ 按 Enter 进入下一步"
	case 3:
		action = "← → 选择语言 → 按 Enter 完成注册"
	}
	content.WriteString(green.Render("  ▶ "+action) + "\n\n")

	// ═══ 底部快捷键 hint ═══
	content.WriteString(dim.Render("  💡  Tab/↓ 下一项 · Shift+Tab/↑ 上一项 · Enter 提交/下一步"))
	content.WriteString("\n")
	content.WriteString(dim.Render("  🔧 高级：:skip 跳过可选字段 · :redeem <token> 兑换通行证"))

	// ═══ 组装卡片 ═══
	card := lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(cardWidth).
		Render(content.String())

	b.WriteString(card)
	b.WriteString("\n\n")

	// 底部连接信息
	b.WriteString(m.connectionLine())
	b.WriteString(m.statusLine())

	return b.String()
}

// renderFieldRow 渲染一行字段（含 label + 当前值 / textinput.View + ✅ / ⚠）
func (m Model) renderFieldRow(label, value string, step int, required bool, validator func(string) bool) string {
	dim := lipgloss.NewStyle().Foreground(cMuted).Faint(true)
	green := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	red := lipgloss.NewStyle().Foreground(cNeonRed).Bold(true)

	var b strings.Builder

	// label 行
	labelStr := label
	if !required {
		labelStr += dim.Render("（可选）")
	}
	b.WriteString(labelStr + "  ")

	// 计算状态
	var statusMark string
	isCurrent := m.registerStep == step
	valid := true
	displayVal := value

	switch step {
	case 0:
		valid = usernameRe.MatchString(value)
	case 1:
		valid = value == "" || displayNameRe.MatchString(value)
	case 2:
		valid = len([]rune(value)) <= 80
	}

	// 当前字段：显示 textinput.View()，用青底黑字突出"正在输入"的状态
	if isCurrent {
		inputStyled := lipgloss.NewStyle().
			Foreground(lipgloss.Color("#0b0b1a")).
			Background(cNeonCyan).
			Bold(true).
			Render(m.currentRegisterInput().View())
		b.WriteString(inputStyled)
		if validator != nil {
			// 自定义校验
		}
	} else {
		// 非当前字段：直接显示值 + 状态
		if displayVal == "" {
			b.WriteString(dim.Render("（空）"))
		} else {
			b.WriteString(displayVal)
		}
	}

	// 状态标记
	if isCurrent {
		// 当前字段：显示输入状态
		if value == "" {
			statusMark = dim.Render("")
		} else if valid {
			statusMark = green.Render("✅ 有效")
		} else {
			statusMark = red.Render("⚠")
		}
	} else {
		if value == "" {
			if required {
				statusMark = red.Render("⚠")
			} else {
				statusMark = "" // optional 空不算问题
			}
		} else if valid {
			statusMark = green.Render("✅ 有效")
		} else {
			statusMark = red.Render("⚠")
		}
	}

	if statusMark != "" {
		b.WriteString("  " + statusMark)
	}

	return b.String()
}

// registerInput 已废弃 — viewRegister 直接用 RenderRegisterCard 完整替换
func (m Model) registerInput() string { return "" }

// connectionLine 一行版连接信息
func (m Model) connectionLine() string {
	loc := m.remoteIP
	switch {
	case m.remoteIP == "127.0.0.1" || m.remoteIP == "::1":
		loc = "localhost"
	case m.geoLoc != "":
		loc = m.geoLoc + " · " + m.remoteIP
	}
	return lipgloss.NewStyle().Foreground(cNeonCyan).Render("  📍 " + loc)
}

// oneLineWelcome 一行欢迎（Geoyuan 彩虹高亮）— 保留给小屏幕 fallback
func (m Model) oneLineWelcome() string {
	return "  🛰️  欢迎，伙伴 — 你已找到通往 " + RainbowText("Geoyuan") + " 的入口"
}

// registerInput 注册输入区（已废弃，viewRegister 直接调 RenderRegisterCard）
func (m Model) registerInput_DEPRECATED() string { return "" }

// headerBarCompact — 精简版 header，去掉右侧用户信息 + 80 宽分隔线（已废弃，保留兼容）
func (m Model) headerBarCompact() string {
	var b strings.Builder
	b.WriteString(styleLogo.Render(" ◆ geoyuan"))
	b.WriteString(styleHeader.Render("  ·  Join Geoyuan  ·"))
	b.WriteString("\n")
	// 短分隔线（只画 40 字符，避免宽终端看起来空）
	b.WriteString(lipgloss.NewStyle().Foreground(colorBrand).Render(strings.Repeat("━", 40)) + "\n")
	return b.String()
}

var (
	usernameRe    = regexp.MustCompile(`^[a-zA-Z0-9-]{3,20}$`)
	displayNameRe = regexp.MustCompile(`^[\p{L} \-]{2,30}$`) // letters (any lang), spaces, hyphens
)

func (m *Model) focusRegisterStep(step int) {
	// 先全失焦
	m.nameInput.Blur()
	m.displayInput.Blur()
	m.taglineInput.Blur()
	m.registerStep = step
	switch step {
	case 0:
		m.nameInput.Focus()
	case 1:
		m.displayInput.Focus()
	case 2:
		m.taglineInput.Focus()
		// step 3: lang, 无焦点输入
	}
}

func (m Model) currentRegisterInput() *textinput.Model {
	switch m.registerStep {
	case 0:
		return &m.nameInput
	case 1:
		return &m.displayInput
	case 2:
		return &m.taglineInput
	}
	return nil
}

func (m Model) updateRegister(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// ── 文本输入字段先让 textinput 处理（step 0/1/2） ──
	var cmd tea.Cmd
	if m.registerStep < 3 {
		inp := m.currentRegisterInput()
		*inp, cmd = inp.Update(msg)
	}

	switch msg.String() {

	// ── :redeem / :auth — 任何步骤都可触发（读 nameInput 的值，因为用户可能在任何字段输入命令） ──
	case "enter":
		// 特殊：在 username 字段检测 redeem/skip 命令
		if m.registerStep == 0 {
			name := strings.TrimSpace(m.nameInput.Value())
			if strings.HasPrefix(name, ":redeem ") || strings.HasPrefix(name, "/redeem ") ||
				strings.HasPrefix(name, ":auth ") || strings.HasPrefix(name, "/auth ") {
				tok := strings.TrimSpace(strings.SplitN(name, " ", 2)[1])
				nm, ok := m.tryRedeem(tok)
				if ok {
					if nm.phase == PhaseWelcome {
						return nm, tea.Tick(1800*time.Millisecond, func(t time.Time) tea.Msg {
							return welcomeDoneMsg{}
						})
					}
					return nm, nil
				}
				return nm, cmd
			}
			if strings.HasPrefix(name, ":skip") {
				// :skip — 用 username 直接提交，跳过可选字段
				return m.submitRegister()
			}
		}

		// Enter 导航逻辑
		switch m.registerStep {
		case 0: // username
			if !usernameRe.MatchString(strings.TrimSpace(m.nameInput.Value())) {
				m.inputErr = "用户名：3-20 位，仅字母 / 数字 / 连字符"
				return m, cmd
			}
			exist, err := m.store.GetUserByUsername(strings.TrimSpace(m.nameInput.Value()))
			if err != nil {
				m.inputErr = "校验失败：" + err.Error()
				return m, cmd
			}
			if exist != nil {
				m.inputErr = "用户名已被占用"
				return m, cmd
			}
			m.inputErr = ""
			m.focusRegisterStep(1)
			return m, textinput.Blink

		case 1: // display name (optional) → 直接下一步
			m.inputErr = ""
			m.focusRegisterStep(2)
			return m, textinput.Blink

		case 2: // tagline (optional) → 下一步
			m.inputErr = ""
			m.focusRegisterStep(3)
			return m, nil

		case 3: // lang → 提交
			return m.submitRegister()
		}

	// ── 导航 ──
	case "tab", "down", "j":
		m.inputErr = ""
		m.focusRegisterStep((m.registerStep + 1) % 4)
		if m.registerStep < 3 {
			return m, textinput.Blink
		}
		return m, nil
	case "shift+tab", "up", "k":
		m.inputErr = ""
		m.focusRegisterStep((m.registerStep + 3) % 4)
		if m.registerStep < 3 {
			return m, textinput.Blink
		}
		return m, nil

	// ── Language 选择（step 3） ──
	case "left", "h":
		if m.registerStep == 3 {
			m.langCursor = 0
			m.inputErr = ""
		}
	case "right", "l":
		if m.registerStep == 3 {
			m.langCursor = 1
			m.inputErr = ""
		}
	case "1":
		if m.registerStep == 3 {
			m.langCursor = 0
		}
	case "2":
		if m.registerStep == 3 {
			m.langCursor = 1
		}
	}

	// 也支持在 nameInput 里直接输入 :redeem / :skip 命令（不按 Enter 也能识别提示）
	if m.registerStep == 0 {
		v := strings.TrimSpace(m.nameInput.Value())
		if v == ":skip" {
			m.inputErr = "💡  按 Enter 仅用用户名提交（跳过可选字段）"
		} else if strings.HasPrefix(v, ":redeem") || strings.HasPrefix(v, "/redeem") {
			m.inputErr = "💡  按 Enter 兑换 token"
		} else {
			// 实时 hint 清掉错误（如果输入有变化）
			if m.inputErr != "" && !strings.HasPrefix(m.inputErr, "💡") {
				// 保留用户之前的错误提示直到下一次 Enter 验证
			}
		}
	}

	return m, cmd
}

// submitRegister 提交注册表单 — 所有必填字段验证后调 CreateUser
func (m Model) submitRegister() (tea.Model, tea.Cmd) {
	username := strings.TrimSpace(m.nameInput.Value())
	displayName := strings.TrimSpace(m.displayInput.Value())
	tagline := strings.TrimSpace(m.taglineInput.Value())

	// 最终校验
	if !usernameRe.MatchString(username) {
		m.inputErr = "用户名：3-20 位，仅字母 / 数字 / 连字符"
		m.focusRegisterStep(0)
		return m, textinput.Blink
	}
	if displayName != "" && !displayNameRe.MatchString(displayName) {
		m.inputErr = "显示名：2-30 位字母 / 空格 / 连字符（可留空）"
		m.focusRegisterStep(1)
		return m, textinput.Blink
	}

	exist, err := m.store.GetUserByUsername(username)
	if err != nil {
		m.inputErr = "数据库错误：" + err.Error()
		return m, nil
	}
	if exist != nil {
		m.inputErr = "用户名已被占用"
		m.focusRegisterStep(0)
		return m, textinput.Blink
	}

	// lang
	lang := "en"
	if m.langCursor == 0 {
		lang = "zh"
	}

	uid, err := m.store.CreateUser(username, m.fp, displayName, tagline, lang)
	if err != nil {
		// 🧠 fingerprint 已绑定旧用户（UNIQUE 冲突）— 自动替换
		// 这是 Switch User 后的正常路径
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "already exists") {
			oldUser, _ := m.store.GetUserByFingerprint(m.fp)
			if oldUser != nil {
				// DELETE 旧用户（会级联删 attempts）
				_ = m.store.DeleteUser(oldUser.ID)
			}
			// 重试 INSERT
			uid, err = m.store.CreateUser(username, m.fp, displayName, tagline, lang)
		}
	}
	if err != nil {
		m.inputErr = "Register failed: " + err.Error()
		return m, nil
	}

	m.user = &store.User{
		ID:                uid,
		Username:          username,
		DisplayName:       displayName,
		Tagline:           tagline,
		Lang:              lang,
		PubKeyFingerprint: m.fp,
		Status:            store.StatusPending,
	}
	m.inputErr = ""
	m.phase = PhaseQuizLoading
	return m, m.startQuizCmd()
}

// tryRedeem 通用 token 兑换逻辑（注册页 / 重试页 / 聊天室 共用）
// 返回 (修改后的 Model, 是否成功触发跳转)
func (m Model) tryRedeem(token string) (Model, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		if m.phase == PhaseRegister {
			m.inputErr = "📝 用法: :redeem <token>"
		} else {
			m.chatLog = append(m.chatLog, chat.Message{
				Type: chat.MsgSystem, Content: "📝 用法: :redeem <token>", Time: time.Now(),
			})
		}
		return m, false
	}

	if m.store == nil {
		return m, false
	}

	wp, err := m.store.GetWebPassByToken(token)
	if err != nil || wp == nil {
		msg := "❌ token 无效或已过期。请在 diliy.cn 重新测试获取新 token。"
		if m.phase == PhaseRegister {
			m.inputErr = msg
		} else {
			m.chatLog = append(m.chatLog, chat.Message{
				Type: chat.MsgSystem, Content: msg, Time: time.Now(),
			})
		}
		return m, false
	}

	if !wp.Passed {
		msg := fmt.Sprintf("⚠ 该 token 对应的 Web 测试未通过（%d/%d）。", wp.Score, wp.Total)
		if m.phase == PhaseRegister {
			m.inputErr = msg
		} else {
			m.chatLog = append(m.chatLog, chat.Message{
				Type: chat.MsgSystem, Content: msg, Time: time.Now(),
			})
		}
		return m, false
	}

	// ✅ 通过！标记 used + 确保用户存在 + 升级 approved
	_ = m.store.MarkWebPassUsed(token)

	if m.user == nil {
		// 新用户：用 web_pass.Username 自动注册
		name := wp.Username
		exist, _ := m.store.GetUserByUsername(name)
		if exist != nil {
			// 用户名已被别人占（极小概率），用 fp 前缀
			name = fmt.Sprintf("user_%s", m.fp[:8])
			for i := 2; ; i++ {
				if e, _ := m.store.GetUserByUsername(name); e == nil {
					break
				}
				name = fmt.Sprintf("user_%s_%d", m.fp[:8], i)
			}
		}
		uid, err := m.store.CreateUser(name, m.fp, "", "", "en")
		if err != nil {
			msg := "注册失败：" + err.Error()
			if m.phase == PhaseRegister {
				m.inputErr = msg
			}
			return m, false
		}
		m.user = &store.User{ID: uid, Username: name, PubKeyFingerprint: m.fp, Status: store.StatusPending, Lang: "en"}
	}
	if m.user.Status != store.StatusApproved {
		_, _ = m.store.DB().Exec("UPDATE users SET status = ? WHERE id = ?", store.StatusApproved, m.user.ID)
		m.user.Status = store.StatusApproved
	}

	// 🎉 成功！
	successMsg := fmt.Sprintf("🎉 兑换成功！Web pass (得分 %d/%d) 已绑定 %s。\n   现在你是 geoyuan 正式成员了 ✨",
		wp.Score, wp.Total, m.user.Username)

	if m.phase == PhaseRegister {
		// 注册页直接进欢迎页 → 聊天室
		m.inputErr = ""
		m.nameInput.SetValue("")
		m.chatLog = append(m.chatLog, chat.Message{
			Type: chat.MsgSystem, Content: successMsg, Time: time.Now(),
		})
		m.phase = PhaseWelcome
		return m, true
	}

	// 非注册页：发消息 + 进聊天室
	m.chatLog = append(m.chatLog, chat.Message{
		Type: chat.MsgSystem, Content: successMsg, Time: time.Now(),
	})

	if m.ChatHub != nil {
		m.ChatHub.Broadcast(chat.Message{
			Type:    chat.MsgSystem,
			Content: fmt.Sprintf("⚡ %s 通过 Web 测试（%d/%d）正式加入 geoyuan！", m.user.Username, wp.Score, wp.Total),
			Time:    time.Now(),
		})
	}

	// 如果当前不在聊天室，进入
	if m.phase != PhaseChat {
		m.enterChat()
	}

	return m, true
}

// ═══════════════════════════════════════════════
//
//	📋 答题页
//
// ═══════════════════════════════════════════════
func (m Model) updateQuiz(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if len(msg.Runes) > 0 {
		for _, r := range msg.Runes {
			if m.phase != PhaseQuiz {
				break
			}
			m.applyQuizKey(string(r))
		}
		return m, nil
	}
	m.applyQuizKey(msg.String())
	return m, nil
}

func (m *Model) applyQuizKey(s string) {
	switch s {
	case "esc", "q", "backspace":
		// 放弃当前答题，回到主菜单（不算正式完成的 quiz，answers 不会保存）
		m.phase = PhaseMenu
		m.menuCursor = 0
		m.quizDeadline = time.Time{} // 清掉倒计时
		return
	case "up", "k":
		if m.selected > 0 {
			m.selected--
		}
	case "down", "j":
		if m.selected < 3 {
			m.selected++
		}
	case "1", "2", "3", "4":
		m.selected = int(s[0] - '1')
		m.commitAndAdvance()
	case "enter", "l", "right":
		m.commitAndAdvance()
	case "x":
		m.showExplain = !m.showExplain
	}
}

func (m Model) viewQuiz() string {
	var b strings.Builder
	q := m.questions[m.cursor]
	total := len(m.questions)
	answered := 0
	for _, a := range m.answers {
		if a >= 0 {
			answered++
		}
	}

	b.WriteString(m.compactHeaderBar())

	cardWidth := adaptiveCardWidth(m.termWidth)
	// 内容区含 padding 左右各 2；文本可用宽 = cardWidth - 4
	innerWidth := cardWidth - 4
	if innerWidth < 10 {
		innerWidth = 10
	}

	var content strings.Builder

	// 📊 进度（自适应宽度）
	content.WriteString(renderQuizProgress(m.cursor, total, m.answers, answered, innerWidth, m.quizCountdown()))
	content.WriteString("\n\n")

	// ❓ 题目（按 innerWidth 换行，正确处理中文双宽）
	question := fmt.Sprintf("❓ Q%d. %s", m.cursor+1, q.Q)
	for _, ln := range wrapText(question, innerWidth) {
		content.WriteString(styleQuestion.Render(ln) + "\n")
	}
	content.WriteString("\n")

	// 选项（换行，续行缩进对齐到选项文本起始列）
	for i, opt := range q.Options {
		letter := string(rune('A' + i))
		sel := i == m.selected
		marker := "  "
		if sel {
			marker = "➤ "
		}
		markerW := displayWidth(marker)
		text := letter + ". " + opt
		lines := wrapText(text, innerWidth-markerW)
		for j, ln := range lines {
			var out string
			if j == 0 {
				out = marker + ln
			} else {
				out = strings.Repeat(" ", markerW) + ln
			}
			if sel {
				content.WriteString(styleOptionSelected.Render(out) + "\n")
			} else {
				content.WriteString(styleOption.Render(out) + "\n")
			}
		}
	}
	content.WriteString("\n")

	// 解析面板（x 键切换：答题界面内联显示正确答案 + 解析）
	if m.showExplain {
		q := m.questions[m.cursor]
		correctText := fmt.Sprintf("%s. %s", string(rune('A'+q.Answer)), q.Options[q.Answer])
		green := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
		gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
		dim := lipgloss.NewStyle().Foreground(cDim)

		content.WriteString(dim.Render("  "+strings.Repeat("─", innerWidth-4)) + "\n")
		for _, ln := range wrapText("✓ 正确答案："+correctText, innerWidth-2) {
			content.WriteString(green.Render("  "+ln) + "\n")
		}
		if q.Explain != "" {
			for _, ln := range wrapText(q.Explain, innerWidth-4) {
				content.WriteString(gold.Render("  💡 "+ln) + "\n")
			}
		}
		content.WriteString("\n")
	}

	// 底部 hint（换行防止窄终端溢出）
	explainHint := "x 查看解析"
	if m.showExplain {
		explainHint = "x 收起解析"
	}
	var hint string
	if m.cursor == total-1 {
		hint = "↑↓/jk 选择 · 1-4 快选 · ⏎ 提交最终答案 · " + explainHint + " · Esc 退出"
	} else {
		hint = "↑↓/jk 选择 · 1-4 快选并前进 · ⏎ 提交前进 · " + explainHint + " · Esc 退出"
	}
	var srcLine string
	if m.quizSource == "LOCAL" {
		srcLine = "⚠ 预生成题库不可用 · 使用内置题库"
	} else {
		srcLine = "🧠 预生成 AI 题库 · 随机一套"
	}
	srcStyle := lipgloss.NewStyle().Foreground(cNeonGold)
	if m.quizSource != "LOCAL" {
		srcStyle = lipgloss.NewStyle().Foreground(cNeonCyan)
	}
	for _, ln := range wrapText(srcLine, innerWidth) {
		content.WriteString(srcStyle.Render(ln) + "\n")
	}
	for _, ln := range wrapText(hint, innerWidth) {
		content.WriteString(lipgloss.NewStyle().Foreground(cMuted).Render(ln) + "\n")
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(cardWidth).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

// renderQuizProgress 单行简洁进度：像素 bar + 百分比 + 当前题号 + 倒计时（自适应宽度）。
func renderQuizProgress(cur, total int, answers []int, answered, width int, countdown string) string {
	if total <= 0 {
		return ""
	}

	posText := fmt.Sprintf("第 %d/%d 题", cur+1, total)
	if width < 22 {
		return lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true).Render(posText)
	}

	pct := answered * 100 / total
	pctText := fmt.Sprintf("%d%%", pct)
	cdSep := ""
	if countdown != "" {
		cdSep = "  "
	}
	// 前导空格(1) + bar + "  "(2) + pct + "  "(2) + pos + cdSep + countdown + 尾空格(1)
	overhead := 1 + 2 + displayWidth(pctText) + 2 + displayWidth(posText) + displayWidth(cdSep) + displayWidth(countdown) + 1
	barWidth := width - overhead
	if barWidth < 4 {
		barWidth = 4
	}
	filled := answered * barWidth / total
	empty := barWidth - filled

	bar := lipgloss.NewStyle().Foreground(cNeonGreen).Render(strings.Repeat("█", filled)) +
		lipgloss.NewStyle().Foreground(cDim).Render(strings.Repeat("░", empty))
	pctStyle := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	posStyle := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)

	return " " + bar + "  " + pctStyle.Render(pctText) + "  " + posStyle.Render(posText) + cdSep + countdown + " "
}

// quizCountdown 返回当前题剩余时间的彩色倒计时（如 "⏱ 0:42"），无截止时间返回空。
// 颜色随剩余时间变化：绿（>30s）→ 黄（10~30s）→ 红（≤10s）。
func (m Model) quizCountdown() string {
	if m.quizDeadline.IsZero() {
		return ""
	}
	remaining := time.Until(m.quizDeadline)
	if remaining < 0 {
		remaining = 0
	}
	secs := int(remaining / time.Second)
	if remaining%time.Second != 0 {
		secs++ // 向上取整，倒计时从整秒开始递减
	}
	text := fmt.Sprintf("⏱ %d:%02d", secs/60, secs%60)
	var color lipgloss.Color
	switch {
	case secs <= 10:
		color = colorDanger // 红：紧张
	case secs <= 30:
		color = cNeonGold // 黄：提醒
	default:
		color = cNeonGreen // 绿：从容
	}
	return lipgloss.NewStyle().Foreground(color).Bold(true).Render(text)
}

// startQuizCmd — 从预生成题库随机取一套（秒开，无需实时 AI 生成）
// 用法: m.phase = PhaseQuizLoading; return m, m.startQuizCmd()
func (m *Model) startQuizCmd() tea.Cmd {
	return func() tea.Msg {
		bank := questions.LoadBank()
		// 优先读本地题库文件（7 天再生成后的持久化存储）
		if b, err := questions.LoadBankFile(questions.BankPath()); err == nil && len(b) > 0 {
			bank = b
			log.Printf("[tui] loaded question bank from local file (%d sets)", len(b))
		}
		if len(bank) > 0 {
			set := bank[rand.Intn(len(bank))]
			return quizLoadedMsg{questions: set, source: "BANK"}
		}
		// 预生成题库缺失时回退到内置题库
		log.Printf("[tui] question bank empty → fallback to builtin")
		return quizLoadedMsg{questions: questions.All(), source: "LOCAL"}
	}
}

// viewQuizLoading — AI 试题生成中（spinner + 进度提示）
func (m Model) viewQuizLoading() string {
	var b strings.Builder
	b.WriteString(m.headerBar())

	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted).Faint(true)

	spinner := m.spinner()
	content := gold.Render("  🧠  正在准备题目...") + "\n\n" +
		cyan.Render("  ") + spinner + "  " + cyan.Render("从预生成题库随机抽取 30 题") + "\n\n" +
		dim.Render("  按 Esc 取消")

	cardWidth := adaptiveCardWidth(m.termWidth)
	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(cardWidth).
		Render(content))

	b.WriteString("\n\n")
	b.WriteString(m.statusLine())
	return b.String()
}

func (m *Model) commitAndAdvance() {
	m.answers[m.cursor] = m.selected
	m.showExplain = false // 切题后收起解析
	if m.cursor < len(m.questions)-1 {
		m.cursor++
		m.selected = 0
		m.resetQuizDeadline()
	} else {
		m.finishQuiz()
	}
}

// resetQuizDeadline 重置当前题倒计时
func (m *Model) resetQuizDeadline() {
	limit := m.quizTimeLimit
	if limit <= 0 {
		limit = QuizTimeLimit
	}
	m.quizDeadline = time.Now().Add(limit)
}

// timeoutAdvance 倒计时超时：不提交答案，标记未答并跳到下一题
func (m *Model) timeoutAdvance() {
	m.showExplain = false
	if m.cursor < len(m.questions)-1 {
		m.cursor++
		m.selected = 0
		m.resetQuizDeadline()
	} else {
		m.finishQuiz()
	}
}

func (m *Model) finishQuiz() {
	total := len(m.questions)
	score := 0
	for i, q := range m.questions {
		if m.answers[i] == q.Answer {
			score++
		}
	}
	passed := score >= PassThreshold
	_ = m.store.RecordAttempt(m.user.ID, score, total, passed)
	m.score = score
	m.passed = passed
	m.Total = total
	m.Score = score
	m.Passed = passed
	m.UserID = m.user.ID
	if passed {
		m.user.Status = store.StatusApproved
	}
	m.phase = PhaseResult
}

// ═══════════════════════════════════════════════
//
//	🏆 结果页 — 霓虹风
//
// ═══════════════════════════════════════════════
func (m Model) viewResult() string {
	var b strings.Builder
	total := len(m.questions)
	pct := 0
	if total > 0 {
		pct = m.score * 100 / total
	}

	b.WriteString(m.compactHeaderBar())

	cardWidth := adaptiveCardWidth(m.termWidth)
	innerWidth := cardWidth - 4
	if innerWidth < 10 {
		innerWidth = 10
	}

	var content strings.Builder

	if m.passed {
		// ── PASS: 霓虹恭喜画面 ──
		content.WriteString(RenderCongratsPass(m.score, total))
		content.WriteString("\n")
		content.WriteString(renderScoreDashboard(m.score, total, pct, m.passed, innerWidth))
		content.WriteString("\n\n")

		content.WriteString(styleSuccessText.Render(
			"  ✓  欢迎加入，" + m.user.Username + "！\n" +
				"  ✓  私密聊天室已解锁\n" +
				"  ✓  全体成员都在等你",
		))
		content.WriteString("\n\n")
		content.WriteString(lipgloss.NewStyle().Foreground(cNeonCyan).Render("  ⏎  Enter 打开主菜单  ·  r 答案解析  ·  q/Esc 退出"))
	} else {
		// ── FAIL: 霓虹未通过画面 ──
		content.WriteString(RenderTryAgainFail(m.score, total))
		content.WriteString("\n")
		content.WriteString(renderScoreDashboard(m.score, total, pct, m.passed, innerWidth))
		content.WriteString("\n\n")

		content.WriteString(styleDangerText.Render(
			fmt.Sprintf("  ✗  还差一点 — 需要 ≥ %d / %d 才能通过", PassThreshold, total)))
		content.WriteString("\n\n")
		content.WriteString(lipgloss.NewStyle().Foreground(cMuted).Render("  r 答案解析  ·  重新 ssh diliy.cn 再试一次  ·  ⏎/q 退出"))
	}

	// 答题回顾（前 8 题）
	content.WriteString("\n\n")
	content.WriteString(lipgloss.NewStyle().Foreground(cNeonGold).Bold(true).Render("━━━ 答题回顾（前 8 题）━━━") + "\n\n")
	limit := 8
	if len(m.questions) < limit {
		limit = len(m.questions)
	}
	for i := 0; i < limit; i++ {
		q := m.questions[i]
		ans := m.answers[i]
		ok := ans == q.Answer
		mark := styleMarkBad.Render("  ✗")
		if ok {
			mark = styleMarkOK.Render("  ✓")
		}
		// 题目换行，避免中文双宽溢出边框
		qText := fmt.Sprintf("%d. %s", i+1, q.Q)
		qLines := wrapText(qText, innerWidth-displayWidth("  ✗  "))
		for j, ln := range qLines {
			if j == 0 {
				content.WriteString(fmt.Sprintf("%s  %s\n", mark, ln))
			} else {
				content.WriteString(fmt.Sprintf("     %s\n", ln))
			}
		}
		if !ok {
			explain := fmt.Sprintf("你的答案：%s   正确答案：%s   💡 %s", letter(ans), letter(q.Answer), q.Explain)
			for _, ln := range wrapText(explain, innerWidth-2) {
				content.WriteString(styleExplain.Render("  "+ln) + "\n")
			}
		}
		content.WriteString("\n")
	}
	if len(m.questions) > limit {
		content.WriteString(styleHint.Render(fmt.Sprintf("... 另有 %d 题未展示", len(m.questions)-limit)))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(cardWidth).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

// ─────────────────────────────────────────────────────────────
//  答案解析（复盘）：逐题查看你的答案 / 正确答案 / 解析
// ─────────────────────────────────────────────────────────────

// viewReview 渲染答案解析视图。
func (m Model) viewReview() string {
	var b strings.Builder
	b.WriteString(m.compactHeaderBar())

	cardWidth := adaptiveCardWidth(m.termWidth)
	innerWidth := cardWidth - 4
	if innerWidth < 10 {
		innerWidth = 10
	}

	total := len(m.questions)
	if total == 0 {
		b.WriteString(m.statusLine())
		return b.String()
	}

	// 统计
	correct, wrong, unanswered := 0, 0, 0
	for i := range m.questions {
		switch {
		case m.answers[i] < 0:
			unanswered++
		case m.answers[i] == m.questions[i].Answer:
			correct++
		default:
			wrong++
		}
	}

	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	green := lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	red := lipgloss.NewStyle().Foreground(colorDanger).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted).Faint(true)

	var content strings.Builder
	content.WriteString(gold.Render("  📖 答案解析  ·  错题复盘") + "\n\n")

	// 汇总条
	summary := fmt.Sprintf("  答对 %d · 答错 %d · 未答 %d", correct, wrong, unanswered)
	if correct+wrong > 0 {
		summary += fmt.Sprintf(" · 正确率 %d%%", correct*100/(correct+wrong))
	}
	content.WriteString(cyan.Render(summary))
	if m.reviewOnlyWrong {
		content.WriteString("  " + green.Render("【只看错题】"))
	}
	content.WriteString("\n\n")

	// 只看错题但全对的情况
	if m.reviewOnlyWrong && wrong == 0 {
		content.WriteString(green.Render("  🎉 全部答对，没有错题！") + "\n\n")
		content.WriteString(dim.Render("  Tab 切回全部 · Esc 返回结果"))
	} else {
		// 题号合法性
		if m.reviewIdx < 0 {
			m.reviewIdx = 0
		}
		if m.reviewIdx >= total {
			m.reviewIdx = total - 1
		}
		q := m.questions[m.reviewIdx]
		ans := m.answers[m.reviewIdx]
		ok := ans == q.Answer

		// 对错标记
		mark := green.Render("  ✓ 答对")
		if !ok {
			if ans < 0 {
				mark = red.Render("  ○ 未作答")
			} else {
				mark = red.Render("  ✗ 答错")
			}
		}
		content.WriteString(mark + "  ")
		content.WriteString(dim.Render(fmt.Sprintf("第 %d / %d 题", m.reviewIdx+1, total)) + "\n\n")

		// 题干
		qText := fmt.Sprintf("  %d. %s", m.reviewIdx+1, q.Q)
		for _, ln := range wrapText(qText, innerWidth-2) {
			content.WriteString(lipgloss.NewStyle().Bold(true).Render(ln) + "\n")
		}
		content.WriteString("\n")

		// 选项（标记你的答案 + 正确答案）
		letters := []string{"A", "B", "C", "D"}
		for i, opt := range q.Options {
			prefix := fmt.Sprintf("    %s. ", letters[i])
			suffix := ""
			style := lipgloss.NewStyle().Foreground(cMuted)
			switch {
			case i == q.Answer && i == ans:
				style = green
				suffix = "  ← 你的答案 ✓ 正确答案"
			case i == q.Answer:
				style = green
				suffix = "  ← 正确答案"
			case i == ans && !ok:
				style = red
				suffix = "  ← 你的答案 ✗"
			}
			for _, ln := range wrapText(prefix+opt+suffix, innerWidth-2) {
				content.WriteString(style.Render(ln) + "\n")
			}
		}
		content.WriteString("\n")

		// 解析
		if q.Explain != "" {
			content.WriteString(gold.Render("  💡 解析") + "\n")
			for _, ln := range wrapText(q.Explain, innerWidth-4) {
				content.WriteString(styleExplain.Render("  "+ln) + "\n")
			}
			content.WriteString("\n")
		}

		// 导航提示
		content.WriteString(dim.Render("  ←/→ 翻题 · w 下一错题 · Tab 只看错题/全部 · Esc 返回结果"))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(cardWidth).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

// updateReview 处理答案解析视图的按键。
func (m Model) updateReview(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "backspace":
		m.phase = PhaseResult
		return m, nil
	case "left", "h":
		m.reviewIdx = m.reviewPrev()
	case "right", "l":
		m.reviewIdx = m.reviewNext()
	case "w":
		m.reviewIdx = m.reviewNextWrong()
	case "tab":
		m.reviewOnlyWrong = !m.reviewOnlyWrong
		if m.reviewOnlyWrong {
			m.reviewIdx = -1
			m.reviewIdx = m.reviewNextWrong()
		} else {
			m.reviewIdx = 0
		}
	}
	return m, nil
}

// reviewNext 返回下一个要显示的题号（只看错题时跳过答对的）。
func (m Model) reviewNext() int {
	for i := m.reviewIdx + 1; i < len(m.questions); i++ {
		if !m.reviewOnlyWrong || m.answers[i] != m.questions[i].Answer {
			return i
		}
	}
	return m.reviewIdx
}

// reviewPrev 返回上一个要显示的题号。
func (m Model) reviewPrev() int {
	for i := m.reviewIdx - 1; i >= 0; i-- {
		if !m.reviewOnlyWrong || m.answers[i] != m.questions[i].Answer {
			return i
		}
	}
	return m.reviewIdx
}

// reviewNextWrong 返回下一道错题的题号（无后续错题时回绕到第一道错题）。
func (m Model) reviewNextWrong() int {
	for i := m.reviewIdx + 1; i < len(m.questions); i++ {
		if m.answers[i] != m.questions[i].Answer {
			return i
		}
	}
	for i := 0; i < len(m.questions); i++ {
		if m.answers[i] != m.questions[i].Answer {
			return i
		}
	}
	return m.reviewIdx
}

// renderScoreDashboard 渲染分数仪表盘（无边框，由外层卡片统一包裹）
func renderScoreDashboard(score, total, pct int, passed bool, width int) string {
	var b strings.Builder

	bigScoreColor := lipgloss.NewStyle().Bold(true).Foreground(colorGold)
	pctColor := colorDanger
	if passed {
		bigScoreColor = lipgloss.NewStyle().Bold(true).Foreground(colorSuccess)
		pctColor = colorSuccess
	}

	// 大分数
	b.WriteString(bigScoreColor.Render(fmt.Sprintf("%d / %d", score, total)))
	b.WriteString("\n")

	// 百分比 + 进度条
	pctStr := fmt.Sprintf("%d%%", pct)
	b.WriteString(lipgloss.NewStyle().Foreground(pctColor).Bold(true).Render(pctStr))
	b.WriteString("  ")
	b.WriteString(renderFancyProgress(score, total, width-displayWidth(pctStr+"  ")))

	// 通过线标记
	threshPct := PassThreshold * 100 / total
	b.WriteString(fmt.Sprintf("\n\n目标线：≥ %d 分（%d%%）", PassThreshold, threshPct))

	return b.String()
}

// renderFancyProgress 精致渐变进度条（自适应宽度）
func renderFancyProgress(cur, total, width int) string {
	if total <= 0 {
		return ""
	}
	suffix := fmt.Sprintf("  %d/%d  (%d%%)", cur, total, cur*100/total)
	barWidth := width - displayWidth("[]") - displayWidth(suffix)
	if barWidth < 4 {
		barWidth = 4
	}
	if barWidth > 40 {
		barWidth = 40
	}
	filled := cur * barWidth / total
	if filled > barWidth {
		filled = barWidth
	}

	filledColor := colorDanger
	if cur*100/total >= 80 {
		filledColor = colorGold
	}
	if cur*100/total >= PassThreshold*100/total {
		filledColor = colorSuccess
	}

	bar := lipgloss.NewStyle().Foreground(filledColor).Render(strings.Repeat("█", filled)) +
		lipgloss.NewStyle().Foreground(colorDim).Render(strings.Repeat("░", barWidth-filled))

	return fmt.Sprintf("[%s]%s", bar, suffix)
}

// ═══════════════════════════════════════════════
//
//	👋 欢迎页（身份已创建，展示免费地理元预览，Enter 进入主菜单）
//
// ═══════════════════════════════════════════════
func (m Model) viewWelcome() string {
	var b strings.Builder
	b.WriteString(m.headerBar())

	var content strings.Builder
	content.WriteString("  " + lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true).
		Render("你的永久地理数字资产"))
	content.WriteString("\n  " + styleHint.Render("世界是块方格布，涂上你的色彩。"))
	content.WriteString("\n\n")

	location := strings.TrimSpace(m.geoLoc)
	lat, lon := geo.LatLonFromIP(m.remoteIP)
	if lat == 0 && lon == 0 {
		lat, lon = 30.2741, 120.1551 // 与铸造页一致：无法定位时降级杭州
		if location == "" {
			location = "杭州（默认预览）"
		}
	}
	if location == "" {
		location = "IP 粗略位置"
	}
	cell := h3.Encode(lat, lon, h3.DefaultRes)
	wallet := m.userWalletAddr()
	walletText := "未连接 · 可稍后绑定"
	if wallet != "" {
		walletText = shortWalletAddr(wallet)
	}
	preview := fmt.Sprintf(
		"  GEOYUAN ID  %s\n  位置        %s\n  地理元      H3 0x%x · %.4f, %.4f · res %d\n  状态        免费预览 · 尚未上链\n  钱包        %s",
		m.user.Username, location, cell.Index, cell.Lat, cell.Lon, cell.Res, walletText,
	)
	content.WriteString(styleCard.Render(preview))
	content.WriteString("\n\n  " + lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true).
		Render("✓ 身份已创建 · 按 Enter 进入地理元菜单"))
	content.WriteString(hintBar("⏎ Enter → 主菜单", "q / Esc → 退出"))

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))
	b.WriteString(m.statusLine())
	return b.String()
}

// ═══════════════════════════════════════════════
//
//	🔁 重测选择
//
// ═══════════════════════════════════════════════
func (m Model) updateRetry(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Retry 页为历史遗留路径：新用户自动跳过答题进入 Welcome。
	// 仍保留此页供 "状态 = pending" 的老账号手动去 AI TEST 或查看身份。
	const retryMax = 3 // 4 项：重新挑战 / 兑换 token / 身份说明 / 退出
	switch msg.String() {
	case "left", "up", "h", "k", "tab":
		if m.retrySel > 0 {
			m.retrySel--
		}
	case "right", "down", "l", "j":
		if m.retrySel < retryMax {
			m.retrySel++
		}
	case "enter":
		switch m.retrySel {
		case 0: // 🎯 重新挑战
			m.phase = PhaseQuizLoading
			return m, m.startQuizCmd()
		case 1: // 🪙 去 AI TEST 页兑换
			m.phase = PhaseAITest
			m.aiTestSel = 1 // 直接高亮兑换选项
			m.aiTestMode = 0
			return m, nil
		case 2: // 🔑 查看身份说明
			m.phase = PhaseIdentity
			return m, nil
		case retryMax: // 🚪 退出
			m.cleanupChat()
			m.Done = true
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m Model) viewRetry() string {
	var b strings.Builder
	b.WriteString(m.headerBar())

	var content strings.Builder
	content.WriteString(styleCardDanger.Render(fmt.Sprintf(
		"  ⚠  %s，你尚未通过准入测试\n\n  别担心，可随时重试 · 答对 24/30 即可解锁全部功能",
		m.user.Username,
	)))

	content.WriteString("\n  你可以：\n\n")

	labels := []string{
		"    🎯  重新挑战 AI 题目",
		"    🪙  兑换 Web token（见 AI TEST 页）",
		"    🔑  查看身份说明",
		"    🚪  退出连接",
	}
	for i, l := range labels {
		marker := "  "
		if i == m.retrySel {
			marker = styleCursor.Render("> ")
		}
		content.WriteString(marker + l + "\n")
	}

	content.WriteString("\n" + styleHint.Render("↑↓ 选择 · 回车确认"))

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

// ═══════════════════════════════════════════════
//
//	💬 聊天室
//
// ═══════════════════════════════════════════════
func (m Model) updateChat(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// ── Esc / Backspace 先拦截 —— 不交给 textinput 处理 ──
	// 逻辑：输入框有内容 → 清空输入框（安全不丢消息）
	//        输入框为空   → 退出 Chat，回到 Menu
	switch msg.String() {
	case "esc":
		if strings.TrimSpace(m.chatInput.Value()) != "" {
			m.chatInput.SetValue("")
			return m, nil
		}
		m.chatInput.Blur()
		m.phase = PhaseMenu
		m.menuCursor = 0
		return m, nil
	case "backspace":
		// Backspace 也做"清空→退出"双步（和 Esc 对称）
		if strings.TrimSpace(m.chatInput.Value()) != "" {
			m.chatInput.SetValue("")
			return m, nil
		}
		m.chatInput.Blur()
		m.phase = PhaseMenu
		m.menuCursor = 0
		return m, nil
	}

	var cmd tea.Cmd
	m.chatInput, cmd = m.chatInput.Update(msg)

	if msg.String() != "enter" {
		return m, cmd
	}

	input := strings.TrimSpace(m.chatInput.Value())
	if input == "" {
		return m, cmd
	}

	if strings.HasPrefix(input, ":") {
		parts := strings.Fields(input)
		switch strings.ToLower(parts[0]) {
		case ":quit", ":exit", ":q":
			m.cleanupChat()
			m.Done = true
			return m, tea.Quit
		case ":help":
			m.chatLog = append(m.chatLog, chat.Message{
				Type: chat.MsgSystem,
				Content: "━━━ 命令列表 ━━━\n" +
					"  :quit / :exit / :q     退出聊天室\n" +
					"  :help                  显示此帮助\n" +
					"  :online                查看在线成员\n" +
					"  :w <user> <msg>        发送私聊消息\n" +
					"  :dm <user> <msg>       同上别名\n" +
					"  /me <action>           发送动作消息",
				Time: time.Now(),
			})
		case ":online":
			if m.ChatHub != nil {
				users := m.ChatHub.Users()
				m.chatLog = append(m.chatLog, chat.Message{
					Type:    chat.MsgSystem,
					Content: fmt.Sprintf("👥 在线 (%d): %s", len(users), strings.Join(users, " · ")),
					Time:    time.Now(),
				})
			}
		case ":w", ":dm":
			if len(parts) < 3 {
				m.chatLog = append(m.chatLog, chat.Message{
					Type:    chat.MsgSystem,
					Content: "⚠ 用法: :w <用户名> <消息内容>",
					Time:    time.Now(),
				})
			} else if m.ChatHub != nil && m.user != nil {
				toName := parts[1]
				content := strings.Join(parts[2:], " ")
				m.ChatHub.SendPrivate(m.user.ID, m.user.Username, toName, content)
			}
		case ":redeem", "/redeem", ":auth", "/auth":
			m, _ = m.tryRedeem(strings.Join(parts[1:], " "))
		default:
			m.chatLog = append(m.chatLog, chat.Message{
				Type:    chat.MsgSystem,
				Content: "⚠ 未知命令。输入 :help 查看帮助。",
				Time:    time.Now(),
			})
		}
	} else if strings.HasPrefix(input, "/me ") {
		// 动作消息
		action := strings.TrimPrefix(input, "/me ")
		msg := chat.Message{
			Type:    chat.MsgChat,
			UserID:  m.user.ID,
			User:    m.user.Username,
			Content: action,
			Time:    time.Now(),
		}
		// 自定义格式（斜体动作）
		m.ChatHub.Broadcast(chat.Message{
			Type:    chat.MsgSystem,
			Content: fmt.Sprintf("  ~~ %s %s", m.user.Username, action),
			Time:    time.Now(),
		})
		_ = msg
	} else if m.ChatHub != nil && m.user != nil {
		m.ChatHub.SendChat(m.user.ID, m.user.Username, input)
	}

	m.chatInput.SetValue("")
	return m, cmd
}

func (m Model) viewChat() string {
	var b strings.Builder

	// Header
	b.WriteString(m.headerBar())

	var content strings.Builder

	// 聊天记录
	start := 0
	if len(m.chatLog) > 80 {
		start = len(m.chatLog) - 80
	}
	for _, msg := range m.chatLog[start:] {
		content.WriteString(renderChatMessage(msg, m.user))
		content.WriteString("\n")
	}
	if start > 0 {
		content.WriteString(styleHint.Render(fmt.Sprintf("... (省略 %d 条历史)", start)) + "\n")
	}

	// 输入框
	content.WriteString("\n")
	content.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(colorAccent).
		Padding(0, 1).
		Render(m.chatInput.View()))

	content.WriteString("\n" + styleHint.Render("Enter 发送 · /w 私聊 · :help 命令 · :quit 退出 · Ctrl+C 断开"))

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

// renderChatMessage 渲染单条聊天消息，区分自己/他人/DM/系统
func renderChatMessage(msg chat.Message, currentUser *store.User) string {
	ts := msg.Time.Format("15:04:05")
	tsStyle := lipgloss.NewStyle().Foreground(colorDim)

	switch msg.Type {
	case chat.MsgSystem:
		return styleChatSystemR.Render(fmt.Sprintf("%s", msg.Content))

	case chat.MsgPrivate:
		sender := styleChatDMR.Render(msg.User)
		return fmt.Sprintf("%s %s → DM %s: %s",
			tsStyle.Render("["+ts+"]"),
			sender,
			msg.TargetName,
			msg.Content)

	default: // MsgChat
		var nameStyle lipgloss.Style
		if currentUser != nil && msg.User == currentUser.Username {
			nameStyle = styleChatSelfR
		} else {
			nameStyle = styleChatOtherR
		}
		return fmt.Sprintf("%s %s: %s",
			tsStyle.Render("["+ts+"]"),
			nameStyle.Render(msg.User),
			msg.Content)
	}
}

// ═══════════════════════════════════════════════
//
//	🔧 工具函数
//
// ═══════════════════════════════════════════════
func letter(i int) string {
	if i < 0 || i > 3 {
		return "-"
	}
	return string(rune('A' + i))
}

// ═══════════════════════════════════════════════
//  📋 Main Menu — 主菜单（Welcome 之后进入）
// ═══════════════════════════════════════════════

var menuItems = []struct {
	icon  string
	label string
	desc  string
}{
	{"🎴", "铸造 Geoyuan 卡片", "在 Polygon 上铸造你的永久地理数字资产"},
	{"🃏", "我的卡片", "查看你已铸造的卡片和 H3 网格"},
	{"🛒", "市场", "浏览并交易社区挂售的卡片"},
	{"💬", "聊天室", "与其他 Geoyuan 建设者交流"},
	{"🔑", "身份与连接", "查看 GY ID · 钱包 · 如何切换 SSH 密钥"},
	{"🚪", "退出", "断开 SSH 连接"},
	{"🌐", "发现", "浏览链上所有已铸造的卡片"},
	{"🧪", "AI TEST", "开发者团队准入测试 · 与卡片功能无关"},
}

// menuCols 按终端宽度选择菜单网格列数，避免横向溢出（终端自动换行 →
// 行数虚增 → 同样触发 AltScreen 滚动/增量重绘错位残影）。
// 单个 panel 渲染宽约 29（Width 28 + 左边框），列间 padX=2。
func menuCols(termWidth int) int {
	switch {
	case termWidth >= 96:
		return 3
	case termWidth >= 62:
		return 2
	default:
		return 1
	}
}

func (m Model) viewMenu() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")

	// slogan 放大展示 + 欢迎语（logo 已由 headerBar 提供）
	b.WriteString(renderHeroSlogan(m.termWidth))
	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Foreground(cNeonPurple).Bold(true).
		Render("  ◆ 欢迎来到 Geoyuan — 选择你的地理元") + "\n\n")

	// Panel Card 网格：按终端宽度自适应列数，保证不横向溢出
	cols := menuCols(m.termWidth)
	padX := 2 // 两个 panel 之间的水平间距

	linesPerCard := 5
	rowCount := (len(menuItems) + cols - 1) / cols
	rows := make([][]string, rowCount)

	for i, item := range menuItems {
		row := i / cols

		// panel border + 内容
		selected := i == m.menuCursor
		panel := renderMenuPanel(item, i, selected)
		rows[row] = append(rows[row], panel)
	}

	// 拼 panel 网格：逐行，每行把 3 个 panel 水平拼起来
	for _, row := range rows {
		var rowLines [][]string // 每 panel 的行
		for _, panel := range row {
			rowLines = append(rowLines, strings.Split(panel, "\n"))
		}
		for l := 0; l < linesPerCard; l++ {
			line := ""
			for pi, panelLines := range rowLines {
				if pi > 0 {
					line += strings.Repeat(" ", padX)
				}
				if l < len(panelLines) {
					line += panelLines[l]
				} else {
					// 补空格对齐
					line += strings.Repeat(" ", 28)
				}
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n") // panel 行之间空一行
	}

	// 底部键位 hint
	b.WriteString(m.statusLine())
	return b.String()
}

// renderMenuPanel 渲染单个菜单 panel card
// index: 全局菜单项索引（0-based），决定数字快捷键 badge
// selected: 是否当前选中
func renderMenuPanel(item struct {
	icon, label, desc string
}, index int, selected bool) string {
	numBadge := lipgloss.NewStyle().Foreground(cMuted).Render(fmt.Sprintf("[%d]", index+1))

	// 边框颜色 + 背景
	borderFG := cBorder
	bg := lipgloss.Color("#1a1a2e")
	titleColor := cText
	descColor := cMuted
	iconStyle := lipgloss.NewStyle().Foreground(cText)

	if selected {
		borderFG = cNeonCyan
		titleColor = cNeonCyan
		descColor = cNeonGreen
		iconStyle = lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	}

	border := lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(borderFG).
		Padding(0, 1).
		Width(28).
		Background(bg)

	titleS := lipgloss.NewStyle().Foreground(titleColor).Bold(true)
	descS := lipgloss.NewStyle().Foreground(descColor).Faint(true)

	// panel 内容
	content := fmt.Sprintf("%s %s\n%s\n%s",
		iconStyle.Render(item.icon),
		titleS.Render(truncate(item.label, 20)),
		"",
		descS.Render(truncate(item.desc, 24)),
	)
	if selected {
		content = numBadge + "  " + content
	} else {
		content = "    " + content
	}

	// 每 panel 5 行高（border 占 3 行 + padding）
	return border.Render(content)
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}

func (m Model) updateMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	cols := menuCols(m.termWidth)
	rows := (len(menuItems) + cols - 1) / cols

	switch msg.String() {
	case "up", "k":
		// 上一行：cursor - cols
		if m.menuCursor >= cols {
			m.menuCursor -= cols
		} else {
			// 第一行 wrap 到最后一行同列
			m.menuCursor = m.menuCursor + (rows-1)*cols
			if m.menuCursor >= len(menuItems) {
				m.menuCursor = len(menuItems) - 1
			}
		}
	case "down", "j":
		// 下一行：cursor + cols
		if m.menuCursor+cols < len(menuItems) {
			m.menuCursor += cols
		} else {
			// 最后一行 wrap 到第一行同列
			m.menuCursor = m.menuCursor % cols
		}
	case "left", "h":
		if m.menuCursor > 0 {
			m.menuCursor--
		} else {
			m.menuCursor = len(menuItems) - 1
		}
	case "right", "l":
		if m.menuCursor < len(menuItems)-1 {
			m.menuCursor++
		} else {
			m.menuCursor = 0
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		// 数字快捷键：直接跳到对应项并自动 Enter 触发
		idx, _ := strconv.Atoi(msg.String())
		if idx >= 1 && idx <= len(menuItems) {
			m.menuCursor = idx - 1
			// 自动执行和 Enter 一样的跳转逻辑
			return m.enterMenuSelection()
		}
	case "enter", " ":
		return m.enterMenuSelection()
	case "q":
		// 全局 Esc 已经拦截了 → QuitConfirm；这里 "q" 也是退出确认
		m.prevPhase = m.phase
		m.phase = PhaseQuitConfirm
		return m, nil
	}
	return m, nil
}

// enterMenuSelection 执行主菜单当前选中项的跳转
// （数字快捷键 1-6 也走这里，抽出来避免 switch 重复）
func (m Model) enterMenuSelection() (tea.Model, tea.Cmd) {
	switch m.menuCursor {
	case 0: // 1 → Mint
		m.mintView = NewPhaseMint(m.mintFn(), m.chainReady(), m.userWalletAddr(), m.remoteIP, m.geoLoc)
		m.phase = PhaseMintCard
		return m, nil
	case 1: // 2 → My Cards
		m.myCardsLoading = true
		m.myCardsErr = nil
		m.showNeighbors = false
		m.phase = PhaseMyCards
		return m, m.loadMyCardsCmd()
	case 2: // 3 → Marketplace
		m.marketLoading = true
		m.marketErr = ""
		m.marketOffset = 0
		m.marketListingSel = 0
		m.phase = PhaseMarket
		return m, m.loadMarketCmd()
	case 3: // 4 → Crew Chat
		m.enterChat()
		return m, tea.Batch(textinput.Blink, receiveMsgs(m.sub))
	case 4: // 5 → 身份与连接（SSH 公钥就是身份，不删除账号或答题记录）
		m.phase = PhaseIdentity
		return m, nil
	case 5: // 6 → Exit
		m.cleanupChat()
		m.Done = true
		return m, tea.Quit
	case 6: // 7 → Discover
		m.discoverLoading = true
		m.discoverErr = nil
		m.discoverOffset = 0
		m.discoverSel = 0
		m.phase = PhaseDiscover
		return m, m.loadDiscoverCmd()
	case 7: // 8 → AI TEST 二级页；不自动开始答题
		m.aiTestSel = 0
		m.aiTestMode = 0
		m.aiTestMsg = ""
		m.redeemInput.Blur()
		m.phase = PhaseAITest
		return m, nil
	}
	return m, nil
}

// switchUser 🔄 切换用户 — 清空当前 TUI 状态，允许用同一个 SSH 指纹重新注册
// ⚠ 注意：Geoyuan 是 SSH pubkey fingerprint = 身份，1 个 key = 1 个账号
// 真正"换身份"需要换 SSH key（ssh-keygen 生成新 key 再连）
// 这里做的是：清 TUI 层 user 状态 → 允许重新注册覆盖旧用户名
func (m *Model) switchUser() {
	// 保留 m.fp — 这是 SSH 连接层身份，不能在 TUI 层清
	// 清 user + 答题状态
	m.user = nil
	m.answers = nil
	m.questions = nil
	m.quizSource = ""
	m.cursor = 0
	m.selected = 0

	// 清聊天
	m.cleanupChat()

	// 重置 textinput 到空状态
	m.nameInput = textinput.New()
	m.nameInput.Placeholder = "用户名（字母数字，3-20）"
	m.nameInput.CharLimit = 20
	m.nameInput.Prompt = "> "
	m.nameInput.Focus()

	m.displayInput = textinput.New()
	m.displayInput.Placeholder = "显示名（可选）"
	m.displayInput.CharLimit = 30
	m.displayInput.Prompt = "> "

	m.taglineInput = textinput.New()
	m.taglineInput.Placeholder = "一句话介绍你自己（可选）"
	m.taglineInput.CharLimit = 80
	m.taglineInput.Prompt = "> "

	m.langCursor = 1
	m.registerStep = 0
	m.inputErr = ""

	m.phase = PhaseRegister
}

// ═══════════════════════════════════════════════
//
//	🎴 Mint 视图处理器
//
// ═══════════════════════════════════════════════
func (m Model) updateMint(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.mintView, cmd = m.mintView.Update(msg)
	if m.mintView.Done() {
		m.phase = PhaseMenu
		m.menuCursor = 0
	}
	// repaint 已在 Update 入口 default case 里统一设了
	return m, cmd
}

// ═══════════════════════════════════════════════
//
//	🃏 My Cards 视图（链上 myCards + metadata）
//
// ═══════════════════════════════════════════════
func (m Model) loadMyCardsCmd() tea.Cmd {
	svc := m.cardService
	addr := m.userWalletAddr()
	if addr == "" {
		addr = "0x0000000000000000000000000000000000000000"
	}
	return func() tea.Msg {
		if svc == nil {
			return myCardsLoadedMsg{err: fmt.Errorf("GeoyuanCard service not available (chain not ready)")}
		}
		cards, err := svc.MyCards(addr)
		if err != nil {
			return myCardsLoadedMsg{err: err}
		}
		return myCardsLoadedMsg{cards: cards}
	}
}

func (m Model) loadNeighborCmd(h3Index uint64, k int) tea.Cmd {
	svc := m.cardService
	addr := m.userWalletAddr()
	if addr == "" {
		addr = "0x0000000000000000000000000000000000000000"
	}
	return func() tea.Msg {
		if svc == nil {
			return neighborLoadedMsg{err: fmt.Errorf("GeoyuanCard service not available")}
		}
		cards, err := svc.NeighborMatch(addr, h3Index, k)
		if err != nil {
			return neighborLoadedMsg{err: err}
		}
		return neighborLoadedMsg{cards: cards}
	}
}

// userWalletAddr — 当前用户的钱包地址（每次按需计算，redeem/注册后会变化）
// 未启用用户独立钱包时回退到部署钱包地址。
func (m Model) userWalletAddr() string {
	if m.walletMgr != nil && m.user != nil && m.user.ID > 0 {
		if a := m.walletMgr.AddressFor(m.user.ID); a != "" {
			return a
		}
	}
	if m.cardService != nil {
		return m.cardService.FromAddr()
	}
	return ""
}

// mintFn — 返回绑定到当前用户钱包的 mint 函数
func (m Model) mintFn() func(card.MintParams) (*card.MintResult, error) {
	mgr := m.walletMgr
	uid := int64(0)
	if m.user != nil {
		uid = m.user.ID
	}
	return func(p card.MintParams) (*card.MintResult, error) {
		if mgr == nil {
			return nil, fmt.Errorf("链上服务不可用")
		}
		return mgr.Mint(uid, p)
	}
}

// chainReady — 链上 mint 是否可用
func (m Model) chainReady() bool {
	return m.walletMgr != nil && m.walletMgr.Ready()
}

func (m Model) viewMyCards() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")
	neon := lipgloss.NewStyle().Foreground(lipgloss.Color("201")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(lipgloss.Color("45")).Bold(true)

	var content strings.Builder

	if m.myCardsLoading {
		content.WriteString("  " + m.spinner() + "  正在从 Polygon Amoy 加载你的卡片...\n")
		content.WriteString(dim.Render("  (this may take 10-30 seconds)\n"))
	} else if m.myCardsErr != nil {
		content.WriteString(red.Render(fmt.Sprintf("  ✗ Failed to load cards: %v", m.myCardsErr)) + "\n\n")
		content.WriteString(dim.Render("  Press R to retry · Esc to return\n"))
	} else if !m.showNeighbors {
		// 我的卡片列表
		content.WriteString(neon.Render("  🃏 Your Geoyuan Cards") + "\n")
		if m.chainReady() {
			content.WriteString(green.Render("  ✓ 已连接 Polygon Amoy") + "\n")
		} else {
			content.WriteString(dim.Render("  (chain not ready — showing cache only)") + "\n")
		}
		if wa := m.userWalletAddr(); wa != "" {
			content.WriteString(dim.Render("  👛 Wallet: "+wa) + "\n")
		}
		content.WriteString("\n")

		if len(m.myCardsCache) == 0 {
			content.WriteString(dim.Render("  📭 You don't own any cards yet.\n"))
			content.WriteString("  Mint your first card from the Main Menu → 🎴 Mint.\n\n")
		} else {
			for i, c := range m.myCardsCache {
				marker := "  "
				if i == m.myCardsSel {
					marker = m.cursorMarker()
				}
				content.WriteString(fmt.Sprintf("%s🎴 Token #%s\n", marker, c.TokenID))
				if c.Title != "" {
					content.WriteString(fmt.Sprintf("     Title:   %s\n", c.Title))
				}
				if c.Desc != "" {
					content.WriteString(fmt.Sprintf("     Desc:    %s\n", truncateLine(c.Desc, 60)))
				}
				if c.Color != "" {
					content.WriteString(fmt.Sprintf("     Color:   %s %s\n", c.Color, colorSwatch(c.Color)))
				}
				if c.H3Index != 0 {
					content.WriteString(fmt.Sprintf("     H3:      0x%x (res=%d)\n", c.H3Index, c.Res))
					content.WriteString(fmt.Sprintf("     Lat/Lon: %.4f, %.4f\n", c.Lat, c.Lon))
				}
				content.WriteString("\n")
			}
		}

		// 邻居匹配入口（基于第一张卡的 H3 cell）
		if len(m.myCardsCache) > 0 && m.myCardsCache[0].H3Index != 0 {
			first := m.myCardsCache[0]
			content.WriteString(dim.Render("  ─────────────────────────────────────\n"))
			content.WriteString("  Press " + cyan.Render("M") + " to find neighbor matches around your first card\n")
			content.WriteString(fmt.Sprintf("    Center cell: 0x%x (k=%d)\n", first.H3Index, m.neighborK))
		}
		content.WriteString(hintBar("R 刷新 · M 查找邻居 · L 挂售此卡 · Esc/← 返回 · q 退出"))
	} else {
		// 邻居匹配结果
		content.WriteString(neon.Render(fmt.Sprintf("  🧭 Neighbor Match — k=%d around 0x%x", m.neighborK, m.neighborH3)) + "\n\n")
		if m.neighborLoading {
			content.WriteString("  " + m.spinner() + "  Loading neighbor matches...\n")
		} else if m.neighborErr != nil {
			content.WriteString(red.Render(fmt.Sprintf("  ✗ Neighbor query failed: %v", m.neighborErr)) + "\n\n")
		} else if len(m.neighborCache) == 0 {
			content.WriteString(dim.Render("  🗺️  No matching cards found in this area yet.\n"))
			content.WriteString("  More travelers minting nearby cards over time → matches will appear.\n\n")
		} else {
			content.WriteString(green.Render(fmt.Sprintf("  Found %d neighbor card(s):\n\n", len(m.neighborCache))))
			for _, c := range m.neighborCache {
				title := c.Title
				if title == "" {
					title = "(no title)"
				}
				content.WriteString(fmt.Sprintf("  🧩 #%s  %s\n", c.TokenID, title))
				if c.H3Index != 0 {
					content.WriteString(fmt.Sprintf("     cell: 0x%x  lat=%.4f lon=%.4f  res=%d\n", c.H3Index, c.Lat, c.Lon, c.Res))
				}
			}
			content.WriteString("\n")
		}
		content.WriteString(hintBar("Esc/← 返回我的卡片 · q 退出"))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

func truncateLine(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func (m Model) updateMyCards(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.phase = PhaseMenu
		m.showNeighbors = false
		return m, nil
	case "r", "R":
		if !m.myCardsLoading {
			m.myCardsLoading = true
			m.myCardsErr = nil
			return m, m.loadMyCardsCmd()
		}
	case "up", "k":
		if !m.showNeighbors && m.myCardsSel > 0 {
			m.myCardsSel--
		}
	case "down", "j":
		if !m.showNeighbors && m.myCardsSel < len(m.myCardsCache)-1 {
			m.myCardsSel++
		}
	case "enter", " ":
		if !m.showNeighbors && len(m.myCardsCache) > 0 && m.myCardsSel < len(m.myCardsCache) {
			return m, m.enterCardDetail(m.myCardsCache[m.myCardsSel], PhaseMyCards, false)
		}
	case "m", "M":
		if !m.showNeighbors && len(m.myCardsCache) > 0 && m.myCardsCache[0].H3Index != 0 && !m.neighborLoading {
			m.neighborK = 2
			m.neighborH3 = m.myCardsCache[0].H3Index
			m.neighborLoading = true
			m.neighborErr = nil
			m.showNeighbors = true
			return m, m.loadNeighborCmd(m.neighborH3, m.neighborK)
		}
	case "l", "L":
		if !m.showNeighbors && len(m.myCardsCache) > 0 {
			// 进入挂售 PhaseListCard（选卡 → 输入价 → 链上 list）
			m.listCardCursor = 0
			m.listCardErr = ""
			m.listCardDone = false
			m.listCardLoading = false
			m.listPriceWei = ""
			ti := textinput.New()
			ti.Prompt = "MATIC 价格: "
			ti.CharLimit = 20
			ti.Placeholder = "0.50 = 0.5 MATIC"
			ti.Focus()
			m.listInput = ti
			m.phase = PhaseListCard
			return m, nil
		}
	}
	return m, nil
}

// ═══════════════════════════════════════════════
//
//	🛒 Marketplace — 全市场挂售浏览 + 购买
//
// ═══════════════════════════════════════════════

const marketPageSize = 10

func (m Model) loadMarketCmd() tea.Cmd {
	svc := m.cardService
	offset := m.marketOffset
	return func() tea.Msg {
		if svc == nil {
			return marketLoadedMsg{err: fmt.Errorf("链上服务不可用")}
		}
		count, err := svc.ListingCount()
		if err != nil {
			return marketLoadedMsg{err: err}
		}
		listings, err := svc.MarketListings(marketPageSize, offset)
		if err != nil {
			return marketLoadedMsg{err: err}
		}
		return marketLoadedMsg{listings: listings, count: count}
	}
}

func (m Model) viewMarket() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")
	neon := lipgloss.NewStyle().Foreground(lipgloss.Color("201")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)

	var content strings.Builder

	if m.marketLoading {
		content.WriteString("  " + m.spinner() + "  正在加载 Geoyuan 市场...\n")
	} else if m.marketErr != "" {
		content.WriteString(red.Render(fmt.Sprintf("  ✗ %v", m.marketErr)) + "\n\n")
		content.WriteString(dim.Render("  R retry · Esc back\n"))
	} else {
		content.WriteString(neon.Render(fmt.Sprintf("  🛒 Geoyuan 市场   （共 %d 个挂售）", m.marketCount)) + "\n\n")

		if len(m.marketListings) == 0 {
			content.WriteString(dim.Render("  📭 No cards listed yet.\n"))
			content.WriteString("  还没有人挂售 — 去「我的卡片」选一张卡，按 L 挂售。\n\n")
		} else {
			for i, l := range m.marketListings {
				prefix := "  "
				if i == m.marketListingSel {
					prefix = m.cursorMarker()
				}
				content.WriteString(prefix)
				content.WriteString(fmt.Sprintf("#%s  %s", l.TokenID, l.Title))
				if l.Color != "" {
					content.WriteString("  " + colorSwatch(l.Color))
				}
				content.WriteString("   ")
				content.WriteString(green.Render(fmt.Sprintf("◎ %s MATIC", l.PriceMATIC)))
				content.WriteString("\n")
				content.WriteString("    ")
				content.WriteString(dim.Render(fmt.Sprintf("Seller: %s  ·  cell: 0x%x  ·  %.4f,%.4f",
					shortAddr(l.Seller), l.H3Index, l.Lat, l.Lon)))
				content.WriteString("\n\n")
			}
		}

		// 分页
		if m.marketCount > marketPageSize {
			page := m.marketOffset / marketPageSize
			totalPages := (m.marketCount + marketPageSize - 1) / marketPageSize
			content.WriteString(dim.Render(fmt.Sprintf("  Page %d/%d", page+1, totalPages)) + "\n")
		}

		content.WriteString(hintBar("↑↓/jk select · Enter details · B buy · N next · P prev · R reload · Esc back"))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

func (m Model) updateMarket(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.phase = PhaseMenu
		return m, nil
	case "r", "R":
		if !m.marketLoading {
			m.marketLoading = true
			m.marketErr = ""
			return m, m.loadMarketCmd()
		}
	case "up", "k":
		if m.marketListingSel > 0 {
			m.marketListingSel--
		}
	case "down", "j":
		if m.marketListingSel < len(m.marketListings)-1 {
			m.marketListingSel++
		}
	case "n", "N":
		if m.marketOffset+marketPageSize < m.marketCount && !m.marketLoading {
			m.marketOffset += marketPageSize
			m.marketListingSel = 0
			m.marketLoading = true
			m.marketErr = ""
			return m, m.loadMarketCmd()
		}
	case "p", "P":
		if m.marketOffset > 0 && !m.marketLoading {
			m.marketOffset -= marketPageSize
			if m.marketOffset < 0 {
				m.marketOffset = 0
			}
			m.marketListingSel = 0
			m.marketLoading = true
			m.marketErr = ""
			return m, m.loadMarketCmd()
		}
	case "enter", " ":
		// Enter 进卡片详情页
		if len(m.marketListings) > 0 {
			l := m.marketListings[m.marketListingSel]
			return m, m.enterCardDetail(card.Card{
				TokenID: l.TokenID,
				Title:   l.Title,
				Color:   l.Color,
				Lat:     l.Lat,
				Lon:     l.Lon,
				H3Index: l.H3Index,
				Owner:   l.Seller,
			}, PhaseMarket, true)
		}
	case "b", "B":
		// B 直接购买选中的 listing
		if len(m.marketListings) == 0 {
			return m, nil
		}
		if !m.chainReady() {
			m.marketErr = "链上钱包未就绪，无法购买"
			return m, nil
		}
		l := m.marketListings[m.marketListingSel]
		return m, m.buyCmd(l.TokenID, l.PriceWei)
	}
	return m, nil
}

// ═══════════════════════════════════════════════
//
//	📦 List Card — 选卡 → 输入价 → 挂售
//
// ═══════════════════════════════════════════════

func (m Model) viewListCard() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")
	neon := lipgloss.NewStyle().Foreground(lipgloss.Color("201")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(lipgloss.Color("45")).Bold(true)
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)

	var content strings.Builder

	if m.listCardLoading {
		content.WriteString("  " + m.spinner() + "  正在向 Polygon Amoy 提交挂售...\n")
		content.WriteString(dim.Render("  (waiting for receipt, 10-60s)") + "\n")
		content.WriteString(hintBar("waiting..."))
	} else if m.listCardDone {
		content.WriteString(green.Render("  ✓ Listing successful!") + "\n\n")
		content.WriteString(dim.Render("  Your card is now on the marketplace."))
		content.WriteString(hintBar("Esc 或 Enter → 返回我的卡片"))
	} else {
		// 选卡列表
		content.WriteString(neon.Render("  🃏 Pick a card to list") + "\n\n")
		if len(m.myCardsCache) == 0 {
			content.WriteString(red.Render("  ✗ No cards to list. Go mint first.\n"))
			content.WriteString(hintBar("Esc → 返回我的卡片"))
		} else {
			for i, c := range m.myCardsCache {
				prefix := "  "
				if i == m.listCardCursor {
					prefix = m.cursorMarker()
				}
				content.WriteString(prefix)
				content.WriteString(fmt.Sprintf("#%s  %s", c.TokenID, c.Title))
				content.WriteString("\n")
				content.WriteString(dim.Render(fmt.Sprintf("    cell: 0x%x  ·  %.4f,%.4f", c.H3Index, c.Lat, c.Lon)))
				content.WriteString("\n\n")
			}

			// 价格输入
			content.WriteString(cyan.Render("  💰 Set price (MATIC):") + "\n\n")
			content.WriteString("  " + m.listInput.View() + "\n")
		}

		if m.listCardErr != "" {
			content.WriteString("\n\n  " + red.Render(m.listCardErr))
		}

		content.WriteString(hintBar("↑↓ pick card · Enter confirm · Esc cancel"))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

func (m Model) updateListCard(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.listCardLoading {
		// loading 阶段也允许 Esc/q 紧急返回 Menu（防止死等链上）
		if msg.String() == "esc" || msg.String() == "q" {
			m.listCardLoading = false
			m.listCardErr = "(已取消挂售)"
			return m, nil
		}
		return m, nil
	}
	if m.listCardDone {
		if msg.String() == "esc" || msg.String() == "enter" {
			m.phase = PhaseMyCards
			m.listCardDone = false
			return m, m.loadMyCardsCmd()
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.listInput, cmd = m.listInput.Update(msg)

	switch msg.String() {
	case "esc", "q", "backspace":
		m.phase = PhaseMyCards
		return m, nil
	case "up", "k":
		if m.listCardCursor > 0 {
			m.listCardCursor--
		}
	case "down", "j":
		if m.listCardCursor < len(m.myCardsCache)-1 {
			m.listCardCursor++
		}
	case "enter":
		if len(m.myCardsCache) == 0 {
			return m, nil
		}
		priceStr := strings.TrimSpace(m.listInput.Value())
		if priceStr == "" {
			m.listCardErr = "请输入价格（0 = 免费）"
			return m, cmd
		}
		if !m.chainReady() {
			m.listCardErr = "链上钱包未就绪"
			return m, cmd
		}
		card := m.myCardsCache[m.listCardCursor]
		return m, m.listCardCmd(card.TokenID, priceStr)
	}
	return m, cmd
}

// ═══════════════════════════════════════════════
//
//	🔧 Async cmds — list/buy 链上操作
//
// ═══════════════════════════════════════════════

func (m Model) listCardCmd(tokenIDstr, priceMATICStr string) tea.Cmd {
	mgr := m.walletMgr
	if mgr == nil {
		return func() tea.Msg { return listCardDoneMsg{err: fmt.Errorf("钱包管理器不可用")} }
	}
	uid := int64(0)
	if m.user != nil {
		uid = m.user.ID
	}
	tid := new(big.Int)
	tid.SetString(tokenIDstr, 10)
	if tid.Sign() == 0 {
		return func() tea.Msg { return listCardDoneMsg{err: fmt.Errorf("无效 token ID: %s", tokenIDstr)} }
	}
	priceWei, err := maticToWei(priceMATICStr)
	if err != nil {
		return func() tea.Msg { return listCardDoneMsg{err: err} }
	}

	return func() tea.Msg {
		_, _, err := mgr.List(uid, tid, priceWei)
		if err != nil {
			return listCardDoneMsg{err: err}
		}
		return listCardDoneMsg{}
	}
}

func (m Model) buyCmd(tokenIDstr, priceWeiStr string) tea.Cmd {
	mgr := m.walletMgr
	if mgr == nil {
		return func() tea.Msg { return buyDoneMsg{err: fmt.Errorf("钱包管理器不可用")} }
	}
	uid := int64(0)
	if m.user != nil {
		uid = m.user.ID
	}
	tid := new(big.Int)
	tid.SetString(tokenIDstr, 10)
	if tid.Sign() == 0 {
		return func() tea.Msg { return buyDoneMsg{err: fmt.Errorf("无效 token ID")} }
	}
	valueWei, ok := new(big.Int).SetString(priceWeiStr, 10)
	if !ok {
		return func() tea.Msg { return buyDoneMsg{err: fmt.Errorf("无效价格: %s", priceWeiStr)} }
	}

	return func() tea.Msg {
		_, _, err := mgr.Buy(uid, tid, valueWei)
		if err != nil {
			return buyDoneMsg{err: err}
		}
		return buyDoneMsg{}
	}
}

// ── 小工具 ──
func shortAddr(addr string) string {
	if len(addr) <= 10 {
		return addr
	}
	return addr[:6] + "…" + addr[len(addr)-4:]
}

// maticToWei — MATIC 字符串 → wei big.Int
func maticToWei(s string) (*big.Int, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil, fmt.Errorf("价格解析失败: %v", err)
	}
	if f < 0 {
		return nil, fmt.Errorf("价格不能为负")
	}
	// MATIC 18 位精度
	wei := new(big.Float).Mul(big.NewFloat(f), big.NewFloat(1e18))
	out := new(big.Int)
	wei.Int(out)
	return out, nil
}

// ═══════════════════════════════════════════════
//
//	⚠️ 退出确认弹窗（PhaseQuitConfirm）
//
// ═══════════════════════════════════════════════

func (m Model) viewQuitConfirm() string {
	// 纯 modal — 不渲染底层（避免 textinput 光标泄漏 / 半透明露底）
	var b strings.Builder
	b.WriteString(strings.Repeat("\n", 2)) // 顶部 padding

	warn := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
	neon := lipgloss.NewStyle().Foreground(lipgloss.Color("201")).Bold(true)
	gold := lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Bold(true)

	content := strings.Join([]string{
		warn.Render("⚠  你想做什么？"),
		"",
		"  " + green.Render("y / Enter") + "  →  断开 SSH 连接",
		"  " + gold.Render("u") + "        →  切换用户（清除会话）",
		"  " + neon.Render("n / Esc") + "  →  留在当前页（回到" + phaseLabel(m.prevPhase) + "）",
	}, "\n")

	box := lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(lipgloss.Color("201")).
		Padding(0, 2).
		Render(content)

	b.WriteString(lipgloss.PlaceHorizontal(m.termWidth, lipgloss.Center, box))
	b.WriteString("\n")
	b.WriteString(hintBar("y → 退出", "u → 身份说明", "n / Esc → 留在当前页"))

	return b.String()
}

func (m Model) updateQuitConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y", "enter":
		m.cleanupChat()
		m.Done = true
		return m, tea.Quit
	case "u", "U":
		// SSH 指纹无法在当前连接内更换；展示身份说明，避免删除原账号。
		m.phase = PhaseIdentity
		return m, nil
	case "n", "N", "esc":
		m.phase = m.prevPhase
		return m, nil
	}
	return m, nil
}

// phaseLabel 把 Phase 转成人眼可读的短标签
func phaseLabel(p Phase) string {
	switch p {
	case PhaseMenu:
		return "主菜单"
	case PhaseWelcome:
		return "欢迎"
	case PhaseAITest:
		return "AI TEST"
	case PhaseIdentity:
		return "身份与连接"
	case PhaseMyCards:
		return "我的卡片"
	case PhaseMarket:
		return "市场"
	case PhaseListCard:
		return "挂售"
	case PhaseMintCard:
		return "铸造卡片"
	case PhaseChat:
		return "聊天室"
	}
	return "上一页"
}

// ═══════════════════════════════════════════════
//
//	? 帮助浮层（PhaseHelp）
//
// ═══════════════════════════════════════════════

func (m Model) viewHelpOverlay() string {
	// 先渲染底层页面（让 Braille logo + headerBar 保留）
	var bg string
	switch m.prevPhase {
	case PhaseRegister:
		bg = m.viewRegister()
	case PhaseQuizLoading:
		bg = m.viewQuizLoading()
	case PhaseQuiz:
		bg = m.viewQuiz()
	case PhaseResult:
		bg = m.viewResult()
	case PhaseWelcome:
		bg = m.viewWelcome()
	case PhaseRetry:
		bg = m.viewRetry()
	case PhaseAITest:
		bg = m.viewAITest()
	case PhaseIdentity:
		bg = m.viewIdentity()
	case PhaseMenu:
		bg = m.viewMenu()
	case PhaseMyCards:
		bg = m.viewMyCards()
	case PhaseMarket:
		bg = m.viewMarket()
	case PhaseListCard:
		bg = m.viewListCard()
	case PhaseChat:
		bg = m.viewChat()
	case PhaseMintCard:
		bg = m.mintView.View(m.termWidth, m.termHeight, m.geoLoc)
		if idx := strings.Index(bg, "\n\n"); idx > 0 {
			bg = bg[idx+2:]
		}
		bg = m.headerBar() + bg
	case PhaseCardDetail:
		bg = m.viewCardDetail()
	case PhaseDiscover:
		bg = m.viewDiscover()
	case PhaseProfile:
		bg = m.viewProfile()
	default:
		bg = m.viewMenu()
	}

	var b strings.Builder
	neon := lipgloss.NewStyle().Foreground(lipgloss.Color("201")).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(lipgloss.Color("45")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)

	// 半透明遮罩层：底部弹出 modal
	b.WriteString(bg)
	b.WriteString(strings.Repeat("\n", 1))

	// 顶部标题
	b.WriteString("  " + neon.Render("◆ GEoYUAN  快捷键说明"))
	b.WriteString("  " + dim.Render("（按任意键或 Esc 关闭）"))
	b.WriteString("\n\n")

	// 全局（所有页面）
	b.WriteString("  " + cyan.Render("全局（任意页面）") + "\n")
	b.WriteString("  " + green.Render("?"+strings.Repeat(" ", 14)) + "打开/关闭本帮助\n")
	b.WriteString("  " + green.Render("Esc") + strings.Repeat(" ", 13) + "返回上一页 / 确认退出\n")
	b.WriteString("  " + green.Render("Ctrl+C") + strings.Repeat(" ", 10) + "强制退出\n")
	b.WriteString("\n")

	// 主菜单
	b.WriteString("  " + cyan.Render("主菜单") + "\n")
	b.WriteString("  " + green.Render("↑ / ↓  或  j / k") + strings.Repeat(" ", 3) + "导航选项\n")
	b.WriteString("  " + green.Render("1 - 7") + strings.Repeat(" ", 13) + "直接跳转\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "选择当前项\n")
	b.WriteString("\n")

	// My Cards
	b.WriteString("  " + cyan.Render("我的卡片") + "\n")
	b.WriteString("  " + green.Render("R") + strings.Repeat(" ", 14) + "从链上刷新\n")
	b.WriteString("  " + green.Render("M") + strings.Repeat(" ", 14) + "查找邻居卡\n")
	b.WriteString("  " + green.Render("L") + strings.Repeat(" ", 14) + "挂售此卡\n")
	b.WriteString("  " + green.Render("↑ / ↓") + strings.Repeat(" ", 10) + "选择卡片\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "卡片详情\n")
	b.WriteString("\n")

	// Marketplace
	b.WriteString("  " + cyan.Render("市场") + "\n")
	b.WriteString("  " + green.Render("↑ / ↓  或  j / k") + strings.Repeat(" ", 3) + "选择挂售\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "卡片详情\n")
	b.WriteString("  " + green.Render("B") + strings.Repeat(" ", 14) + "购买选中\n")
	b.WriteString("  " + green.Render("N / P") + strings.Repeat(" ", 12) + "下一页 / 上一页\n")
	b.WriteString("  " + green.Render("R") + strings.Repeat(" ", 14) + "刷新挂售\n")
	b.WriteString("\n")

	// Discover
	b.WriteString("  " + cyan.Render("发现") + "\n")
	b.WriteString("  " + green.Render("↑ / ↓  或  j / k") + strings.Repeat(" ", 3) + "选择卡片\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "卡片详情\n")
	b.WriteString("  " + green.Render("N / P") + strings.Repeat(" ", 12) + "下一页 / 上一页\n")
	b.WriteString("  " + green.Render("R") + strings.Repeat(" ", 14) + "刷新\n")
	b.WriteString("\n")

	// Card Detail
	b.WriteString("  " + cyan.Render("卡片详情") + "\n")
	b.WriteString("  " + green.Render("B") + strings.Repeat(" ", 14) + "购买（若已挂售）\n")
	b.WriteString("  " + green.Render("L") + strings.Repeat(" ", 14) + "挂售（我的卡）\n")
	b.WriteString("  " + green.Render("M") + strings.Repeat(" ", 14) + "邻居（我的卡）\n")
	b.WriteString("  " + green.Render("U") + strings.Repeat(" ", 14) + "查看主人主页\n")
	b.WriteString("  " + green.Render("Esc") + strings.Repeat(" ", 13) + "返回\n")
	b.WriteString("\n")

	// List Card
	b.WriteString("  " + cyan.Render("挂售卡片") + "\n")
	b.WriteString("  " + green.Render("↑ / ↓  或  j / k") + strings.Repeat(" ", 3) + "选择要挂售的卡\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "确认挂售\n")
	b.WriteString("  " + green.Render("Esc") + strings.Repeat(" ", 13) + "取消 / 返回\n")
	b.WriteString("\n")

	// Quiz
	b.WriteString("  " + cyan.Render("答题") + "\n")
	b.WriteString("  " + green.Render("1 - 4") + strings.Repeat(" ", 13) + "选择答案\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "下一题\n")
	b.WriteString("\n")

	// Chat
	b.WriteString("  " + cyan.Render("聊天室") + "\n")
	b.WriteString("  " + green.Render("Enter") + strings.Repeat(" ", 13) + "发送消息\n")
	b.WriteString("  " + green.Render("Esc") + strings.Repeat(" ", 13) + "离开聊天\n")
	b.WriteString("\n")

	b.WriteString(dim.Render("  按任意键关闭  ·  玩得开心！🌍"))
	return b.String()
}

func (m Model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// 任意键关闭帮助浮层，回到之前的页面
	m.phase = m.prevPhase
	return m, nil
}

// ═══════════════════════════════════════════════
//  🃏 卡片详情页（Market/MyCards/Discover 复用）
// ═══════════════════════════════════════════════

// colorSwatch — 渲染颜色色块（hex → ■ 前景色）
func colorSwatch(color string) string {
	if color == "" {
		return ""
	}
	hex := strings.TrimPrefix(color, "#")
	if len(hex) != 6 {
		return "■"
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("■")
}

// enterCardDetail — 进入单张卡片详情页（设置来源 + 预反查 owner + 异步加载完整信息）
func (m *Model) enterCardDetail(c card.Card, from Phase, listed bool) tea.Cmd {
	m.cardDetail = c
	m.cardDetailFrom = from
	m.cardDetailListed = listed
	m.cardDetailOwner = m.findUserByAddr(c.Owner)
	m.cardDetailLoading = true
	m.phase = PhaseCardDetail
	return m.loadCardDetailCmd()
}

// loadCardDetailCmd — 异步加载单张卡的完整信息（含 Desc/Res/Timestamp，Market 进入时补齐）
func (m Model) loadCardDetailCmd() tea.Cmd {
	svc := m.cardService
	tokenID := m.cardDetail.TokenID
	return func() tea.Msg {
		if svc == nil {
			return cardDetailLoadedMsg{err: fmt.Errorf("链上服务不可用")}
		}
		id, err := strconv.ParseUint(tokenID, 10, 64)
		if err != nil {
			return cardDetailLoadedMsg{err: err}
		}
		c, err := svc.GetCard(id)
		if err != nil {
			return cardDetailLoadedMsg{err: err}
		}
		return cardDetailLoadedMsg{card: *c}
	}
}

func (m Model) viewCardDetail() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")

	neon := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted)

	c := m.cardDetail
	var content strings.Builder
	content.WriteString(neon.Render(fmt.Sprintf("  🎴 Geoyuan Card #%s", c.TokenID)) + "\n")
	content.WriteString(dim.Render("  ─────────────────────────────────") + "\n\n")

	if c.Title != "" {
		content.WriteString(fmt.Sprintf("  Title:      %s\n", c.Title))
	}
	if m.cardDetailLoading {
		content.WriteString("  " + m.spinner() + "  Loading full details...\n")
	}
	if c.Desc != "" {
		content.WriteString(fmt.Sprintf("  Desc:       %s\n", c.Desc))
	}
	if c.Color != "" {
		content.WriteString(fmt.Sprintf("  Color:      %s  %s\n", c.Color, colorSwatch(c.Color)))
	}
	if c.H3Index != 0 {
		content.WriteString(fmt.Sprintf("  H3 cell:    0x%x (res=%d)\n", c.H3Index, c.Res))
		content.WriteString(fmt.Sprintf("  Lat/Lon:    %.4f, %.4f\n", c.Lat, c.Lon))
	}
	if c.Owner != "" {
		ownerLine := fmt.Sprintf("  Owner:      %s", shortAddr(c.Owner))
		if m.cardDetailOwner != nil {
			ownerLine += fmt.Sprintf("  (@%s)", m.cardDetailOwner.Username)
		}
		content.WriteString(ownerLine + "\n")
	}
	if c.Timestamp > 0 {
		content.WriteString(fmt.Sprintf("  Minted:     %s\n", time.Unix(c.Timestamp, 0).Format("2006-01-02 15:04")))
	}
	if c.TxHash != "" {
		content.WriteString(fmt.Sprintf("  Tx:         %s\n", shortAddr(c.TxHash)))
	}
	content.WriteString("\n")

	// 操作 hint，根据来源
	switch m.cardDetailFrom {
	case PhaseMarket:
		if m.cardDetailListed {
			content.WriteString(hintBar("B buy · U view owner · Esc back"))
		} else {
			content.WriteString(hintBar("U view owner · Esc back"))
		}
	case PhaseMyCards:
		content.WriteString(hintBar("L list · M neighbors · U view owner · Esc back"))
	default:
		content.WriteString(hintBar("U view owner · Esc back"))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

func (m Model) updateCardDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.phase = m.cardDetailFrom
		return m, nil
	case "b", "B":
		// 从 Market 进入且已挂售才可购买
		if m.cardDetailFrom == PhaseMarket && m.cardDetailListed && m.chainReady() {
			for _, l := range m.marketListings {
				if l.TokenID == m.cardDetail.TokenID {
					return m, m.buyCmd(l.TokenID, l.PriceWei)
				}
			}
		}
	case "l", "L":
		// 从 My Cards 进入，挂售这张卡
		if m.cardDetailFrom == PhaseMyCards {
			for i, c := range m.myCardsCache {
				if c.TokenID == m.cardDetail.TokenID {
					m.listCardCursor = i
					break
				}
			}
			m.listCardErr = ""
			m.listCardDone = false
			m.listCardLoading = false
			m.listPriceWei = ""
			ti := textinput.New()
			ti.Prompt = "MATIC 价格: "
			ti.CharLimit = 20
			ti.Placeholder = "0.50 = 0.5 MATIC"
			ti.Focus()
			m.listInput = ti
			m.phase = PhaseListCard
		}
	case "m", "M":
		// 从 My Cards 进入，邻居匹配
		if m.cardDetailFrom == PhaseMyCards && m.cardDetail.H3Index != 0 && !m.neighborLoading {
			m.neighborK = 2
			m.neighborH3 = m.cardDetail.H3Index
			m.neighborLoading = true
			m.neighborErr = nil
			m.showNeighbors = true
			m.phase = PhaseMyCards
			return m, m.loadNeighborCmd(m.neighborH3, m.neighborK)
		}
	case "u", "U":
		// 查看 owner 个人主页
		if m.cardDetailOwner != nil {
			m.profileUser = m.cardDetailOwner
			m.profileAddr = m.cardDetail.Owner
			m.profileLoading = true
			m.profileErr = nil
			m.profileSel = 0
			m.phase = PhaseProfile
			return m, m.loadProfileCmd()
		}
	}
	return m, nil
}

// ═══════════════════════════════════════════════
//  🌐 Discover — 全网卡片浏览
// ═══════════════════════════════════════════════

const discoverPageSize = 10

func (m Model) loadDiscoverCmd() tea.Cmd {
	svc := m.cardService
	offset := m.discoverOffset
	return func() tea.Msg {
		if svc == nil {
			return discoverLoadedMsg{err: fmt.Errorf("链上服务不可用")}
		}
		cards, count, err := svc.AllCards(offset, discoverPageSize)
		if err != nil {
			return discoverLoadedMsg{err: err}
		}
		return discoverLoadedMsg{cards: cards, count: count}
	}
}

func (m Model) viewDiscover() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")

	neon := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted)
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)

	var content strings.Builder
	if m.discoverLoading {
		content.WriteString("  " + m.spinner() + "  正在从 Polygon Amoy 加载所有卡片...\n")
	} else if m.discoverErr != nil {
		content.WriteString(red.Render(fmt.Sprintf("  ✗ %v", m.discoverErr)) + "\n\n")
		content.WriteString(dim.Render("  R retry · Esc back\n"))
	} else {
		content.WriteString(neon.Render(fmt.Sprintf("  🌐 发现 — 链上每一张卡片   （共 %d 张）", m.discoverCount)) + "\n\n")
		if len(m.discoverCards) == 0 {
			content.WriteString(dim.Render("  📭 No cards minted yet.\n"))
		} else {
			for i, c := range m.discoverCards {
				prefix := "  "
				if i == m.discoverSel {
					prefix = m.cursorMarker()
				}
				content.WriteString(prefix)
				content.WriteString(fmt.Sprintf("#%s  %s", c.TokenID, c.Title))
				if c.Color != "" {
					content.WriteString("  " + colorSwatch(c.Color))
				}
				content.WriteString("\n")
				content.WriteString(dim.Render(fmt.Sprintf("    owner: %s  ·  cell: 0x%x  ·  %.4f,%.4f",
					shortAddr(c.Owner), c.H3Index, c.Lat, c.Lon)))
				content.WriteString("\n\n")
			}
		}

		if m.discoverCount > discoverPageSize {
			page := m.discoverOffset / discoverPageSize
			totalPages := (m.discoverCount + discoverPageSize - 1) / discoverPageSize
			content.WriteString(dim.Render(fmt.Sprintf("  Page %d/%d\n", page+1, totalPages)))
		}
		content.WriteString(hintBar("↑↓/jk select · Enter details · N next · P prev · R reload · Esc back"))
	}

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

func (m Model) updateDiscover(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.phase = PhaseMenu
		return m, nil
	case "r", "R":
		if !m.discoverLoading {
			m.discoverLoading = true
			m.discoverErr = nil
			return m, m.loadDiscoverCmd()
		}
	case "up", "k":
		if m.discoverSel > 0 {
			m.discoverSel--
		}
	case "down", "j":
		if m.discoverSel < len(m.discoverCards)-1 {
			m.discoverSel++
		}
	case "n", "N":
		if m.discoverOffset+discoverPageSize < m.discoverCount && !m.discoverLoading {
			m.discoverOffset += discoverPageSize
			m.discoverSel = 0
			m.discoverLoading = true
			m.discoverErr = nil
			return m, m.loadDiscoverCmd()
		}
	case "p", "P":
		if m.discoverOffset > 0 && !m.discoverLoading {
			if m.discoverOffset >= discoverPageSize {
				m.discoverOffset -= discoverPageSize
			} else {
				m.discoverOffset = 0
			}
			m.discoverSel = 0
			m.discoverLoading = true
			m.discoverErr = nil
			return m, m.loadDiscoverCmd()
		}
	case "enter", " ":
		if len(m.discoverCards) > 0 {
			return m, m.enterCardDetail(m.discoverCards[m.discoverSel], PhaseDiscover, false)
		}
	}
	return m, nil
}

// ═══════════════════════════════════════════════
//  👤 个人主页（他人资料 + 全部卡）
// ═══════════════════════════════════════════════

func (m Model) loadProfileCmd() tea.Cmd {
	svc := m.cardService
	addr := m.profileAddr
	return func() tea.Msg {
		if svc == nil {
			return profileLoadedMsg{err: fmt.Errorf("链上服务不可用")}
		}
		cards, err := svc.MyCards(addr)
		if err != nil {
			return profileLoadedMsg{err: err}
		}
		return profileLoadedMsg{cards: cards}
	}
}

func (m Model) viewProfile() string {
	var b strings.Builder
	b.WriteString(m.headerBar())
	b.WriteString("\n")

	neon := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted)
	green := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)

	var content strings.Builder
	if m.profileUser != nil {
		name := m.profileUser.Username
		if m.profileUser.DisplayName != "" {
			name = m.profileUser.DisplayName
		}
		content.WriteString(neon.Render(fmt.Sprintf("  👤 %s", name)))
		if m.profileUser.DisplayName != "" {
			content.WriteString(dim.Render(fmt.Sprintf("  (@%s)", m.profileUser.Username)))
		}
		content.WriteString("\n")
		if m.profileUser.Tagline != "" {
			content.WriteString(dim.Render(fmt.Sprintf("  %s\n", m.profileUser.Tagline)))
		}
		content.WriteString("\n")
	}

	var hint string
	if m.profileLoading {
		hint = "Esc back"
		content.WriteString("  " + m.spinner() + "  Loading cards...\n")
	} else if m.profileErr != nil {
		hint = "Esc back"
		content.WriteString(red.Render(fmt.Sprintf("  ✗ %v", m.profileErr)) + "\n")
	} else if len(m.profileCards) == 0 {
		hint = "Esc back"
		content.WriteString(dim.Render("  📭 This user has no cards yet.\n"))
	} else {
		hint = "↑↓ select · Enter details · Esc back"
		content.WriteString(green.Render(fmt.Sprintf("  Cards (%d):\n\n", len(m.profileCards))))
		for i, c := range m.profileCards {
			marker := "  "
			if i == m.profileSel {
				marker = m.cursorMarker()
			}
			line := fmt.Sprintf("%s🎴 #%s  %s", marker, c.TokenID, c.Title)
			if c.Color != "" {
				line += "  " + colorSwatch(c.Color)
			}
			content.WriteString(line + "\n")
		}
	}
	content.WriteString("\n")
	content.WriteString(hintBar(hint))

	b.WriteString(lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(adaptiveCardWidth(m.termWidth)).
		Render(content.String()))

	b.WriteString(m.statusLine())
	return b.String()
}

func (m Model) updateProfile(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "backspace", "q":
		m.phase = PhaseCardDetail
		return m, nil
	case "up", "k":
		if m.profileSel > 0 {
			m.profileSel--
		}
	case "down", "j":
		if m.profileSel < len(m.profileCards)-1 {
			m.profileSel++
		}
	case "enter", " ":
		if len(m.profileCards) > 0 && m.profileSel < len(m.profileCards) {
			return m, m.enterCardDetail(m.profileCards[m.profileSel], PhaseProfile, false)
		}
	}
	return m, nil
}

// findUserByAddr — 通过钱包地址反查用户（BIP44 派生地址匹配）
func (m Model) findUserByAddr(addr string) *store.User {
	if addr == "" || m.walletMgr == nil || m.store == nil {
		return nil
	}
	users, err := m.store.ListApprovedUsers()
	if err != nil {
		return nil
	}
	for i := range users {
		if strings.EqualFold(m.walletMgr.AddressFor(users[i].ID), addr) {
			return &users[i]
		}
	}
	return nil
}
