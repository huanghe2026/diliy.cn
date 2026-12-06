// Package tui 视觉组件 — 霓虹 Cyberpunk 风
// 集中管理所有 ASCII art logo、渐变渲染、视觉组件
package tui

import (
	_ "embed"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// theme 当前主题实例 — init() 时构造。
// lipgloss v1 内部已封装 colorprofile 自动检测（真彩→256→ANSI16 降级），
// 这里只负责集中颜色 token。
var theme Theme

func init() {
	theme = newTheme()
	log.Printf("geoyuan tui theme init (lipgloss auto color downgrade enabled)\n")
}

// Theme 集中所有视觉 token（颜色 + 样式）。
// 一处改全局换色，所有 lipgloss.Color 在 v1 里会自动按 profile 降级到 256/ANSI16。
type Theme struct {
	// ── Brand / Fauve 三原色（masthead + logo 专用）──
	KleinBlue     lipgloss.Color // IKB International Klein Blue #002FA7
	MatisseYellow lipgloss.Color // 马蒂斯镉黄 #FDE047（Y 字母）
	VermilionRed  lipgloss.Color // 朱砂红 #E32636（headrule accent）

	// ── 现有 cXxx 别名（不破坏 app.go 中数百处引用）──
	NeonPurple lipgloss.Color
	NeonCyan   lipgloss.Color
	NeonGold   lipgloss.Color
	NeonGreen  lipgloss.Color
	NeonRed    lipgloss.Color
	Muted      lipgloss.Color
	Text       lipgloss.Color
	Border     lipgloss.Color
}

// newTheme 构造 Theme。
// 色值与原 cXxx 保持一致，仅把 inline "#002FA7" 等收归一处。
func newTheme() Theme {
	return Theme{
		KleinBlue:     lipgloss.Color("#002FA7"),
		MatisseYellow: lipgloss.Color("#FDE047"),
		VermilionRed:  lipgloss.Color("#E32636"),

		NeonPurple: lipgloss.Color("#3b82f6"),
		NeonCyan:   lipgloss.Color("#06b6d4"),
		NeonGold:   lipgloss.Color("#f59e0b"),
		NeonGreen:  lipgloss.Color("#22c55e"),
		NeonRed:    lipgloss.Color("#ef4444"),
		Muted:      lipgloss.Color("#94a3b8"),
		Text:       lipgloss.Color("#e2e8f0"),
		Border:     lipgloss.Color("#475569"),
	}
}

// ── embed 资源 ──

//go:embed assets/geoyuan_logo_braille.txt
var geoyuanLogoBraille string

//go:embed assets/geoyuan_logo_halfblock.txt
var geoyuanLogoHalfblock string

//go:embed assets/geoyuan_logo_fallback.txt
var geoyuanLogoFallback string

//go:embed assets/geoyuan_splash.txt
var geoyuanSplash string

//go:embed assets/geoyuan_splash_braille.txt
var geoyuanSplashBraille string

// SplashTier 两层 splash fallback
type SplashTier int

const (
	SplashTierBraille SplashTier = iota // Braille 高密度（width ≥ 80）
	SplashTierBoxed                     // ╔═╗ 朴素版（任何终端）
)

// RenderSplash 启动欢迎横幅 — 两层 fallback
func RenderSplash(width int) string {
	if width >= 80 {
		return geoyuanSplashBraille
	}
	return geoyuanSplash
}

// displayWidth uses the same ANSI/grapheme-aware measurement as Lip Gloss.
func displayWidth(s string) int {
	return ansi.StringWidth(s)
}

func trimLogoLine(line string) string {
	visible := strings.TrimRight(ansi.Strip(line), " ")
	if visible == "" {
		return ""
	}
	return ansi.Cut(line, 0, displayWidth(visible))
}

func stripLogoTrailingSpace(logo string) string {
	var b strings.Builder
	for _, rawLine := range strings.Split(logo, "\n") {
		line := trimLogoLine(rawLine)
		if line != "" {
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	return b.String()
}

const logoWidthMargin = 2

var cyberpunkGradient = [][3]int{
	{37, 99, 235},
	{67, 56, 202},
	{124, 58, 237},
	{168, 85, 247},
	{236, 72, 153},
	{8, 145, 178},
	{34, 211, 238},
	{56, 189, 248},
}

func renderBrailleGradient(art string) string {
	lines := strings.Split(strings.TrimRight(art, "\n"), "\n")
	var b strings.Builder
	for _, line := range lines {
		b.WriteString("\x1b[1m")
		for _, r := range []rune(line) {
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm%c", kleinBlue[0], kleinBlue[1], kleinBlue[2], r)
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}

// ── 克莱因蓝 + 马蒂斯黄 ──
// kleinBlue 克莱因蓝 (International Klein Blue) RGB(0, 47, 167)
var kleinBlue = [3]int{0, 47, 167}

// matisseYellow 马蒂斯镉黄 RGB(253, 224, 71)
var matisseYellow = [3]int{253, 224, 71}

// letterSpan 字母在紧凑 GEOYUAN block art（每字母 4 像素列）中的 rune 列范围。
// row0 精确：G(1-4) E(6-9) O(11-14) Y(16-19) U(21-24) A(26-29) N(31-34)
var letterSpan = map[rune][2]int{
	'G': {1, 4},
	'E': {6, 9},
	'O': {11, 14},
	'Y': {16, 19},
	'U': {21, 24},
	'A': {26, 29},
	'N': {31, 34},
}

// logoPixelColor 返回指定 art 列的前景 + 背景颜色。
// 默认克莱因蓝；Y 列单独马蒂斯黄。
func logoPixelColor(x int) (fg, bg [3]int) {
	fg = kleinBlue
	bg = [3]int{0, 0, 0} // 黑底突出纯色
	if span, ok := letterSpan['Y']; ok && x >= span[0] && x <= span[1] {
		fg = matisseYellow
	}
	return
}

// geoyuanLogoNeon 紧凑版 GEOYUAN ASCII block 艺术字（4 列像素 × 7 字母，总宽 36 列）
const geoyuanLogoNeon = `
 ████ ████ ████ █  █ █  █  ██  █  █
 █    █    █  █ █  █ █  █ █  █ ██ █
 █ ██ ███  █  █  ██  █  █ ████ █ ██
 █    █    █  █   █  █  █ █  █ █  █
 ████ ████ ████   █  ████ █  █ █  █
`

// renderKleinGlowLogo 渲染克莱因蓝 + 马蒂斯黄 Y。
func renderKleinGlowLogo(width int) string {
	if width <= 0 {
		return ""
	}
	lines := strings.Split(strings.Trim(geoyuanLogoNeon, "\n"), "\n")
	maxW := maxLogoWidth(geoyuanLogoNeon)
	if maxW+2 > width {
		if maxLogoWidth(geoyuanLogoFallback)+logoWidthMargin <= width {
			return centerLogo(geoyuanLogoFallback, width)
		}
		return renderCompactLogo(width)
	}

	leftPad := 2

	var b strings.Builder
	for _, line := range lines {
		b.WriteString(strings.Repeat(" ", leftPad))
		for x, r := range []rune(line) {
			if r == ' ' {
				b.WriteRune(' ')
				continue
			}
			fg, _ := logoPixelColor(x)
			fmt.Fprintf(&b, "\x1b[1;38;2;%d;%d;%dm█", fg[0], fg[1], fg[2])
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}

// renderNeonGlowLogo 保留原 fallback 行为但切换到克莱因蓝 + 黄 Y。
func renderNeonGlowLogo(width int) string {
	return renderKleinGlowLogo(width)
}

// renderSlogan 渲染品牌 slogan「Card your life」居中克莱因蓝
func renderSlogan(width int) string {
	if width <= 0 {
		return ""
	}
	text := "◆ Card your life ◆"
	if displayWidth(text)+2 > width {
		text = "Card your life"
		if displayWidth(text)+2 > width {
			return ""
		}
	}
	leftPad := 2
	style := lipgloss.NewStyle().Bold(true).Foreground(theme.KleinBlue)
	return strings.Repeat(" ", leftPad) + style.Render(text) + "\x1b[0m\n"
}

// appVersion 当前版本号（masthead 元信息展示）
const appVersion = "1.0.0"

// mastheadSpectrum 顶部装饰条的鲜艳光谱色带（红→橙→黄→绿→青→蓝→靛→紫→粉）。
var mastheadSpectrum = [][3]int{
	{255, 59, 48},  // 红
	{255, 120, 0},  // 橙
	{255, 204, 0},  // 黄
	{52, 199, 89},  // 绿
	{0, 199, 190},  // 青
	{0, 122, 255},  // 蓝
	{88, 86, 214},  // 靛
	{175, 82, 222}, // 紫
	{255, 45, 149}, // 粉
}

// spectrumAt 在 mastheadSpectrum 上按 t∈[0,1] 做线性插值，得到平滑的彩虹色。
func spectrumAt(t float64) [3]int {
	n := len(mastheadSpectrum)
	if n == 0 {
		return kleinBlue
	}
	if t <= 0 || n == 1 {
		return mastheadSpectrum[0]
	}
	if t >= 1 {
		return mastheadSpectrum[n-1]
	}
	pos := t * float64(n-1)
	i := int(pos)
	frac := pos - float64(i)
	a, b := mastheadSpectrum[i], mastheadSpectrum[i+1]
	return [3]int{
		int(float64(a[0]) + (float64(b[0])-float64(a[0]))*frac),
		int(float64(a[1]) + (float64(b[1])-float64(a[1]))*frac),
		int(float64(a[2]) + (float64(b[2])-float64(a[2]))*frac),
	}
}

// renderMasthead 编辑式 masthead：彩虹光谱顶栏 + 1 行呼吸间距 + 克莱因蓝 logo + slogan + meta
// 总高度 9 行（顶栏1 + 空行1 + logo5 + slogan1 + meta1），保证 VS Code 内嵌终端可见
func renderMasthead(width int) string {
	if width <= 0 {
		return ""
	}

	if width < 42 {
		return renderKleinGlowLogo(width) + renderSlogan(width)
	}

	var b strings.Builder

	// ── 顶栏：彩虹光谱粗条 █ ──
	ruleW := 36
	for x := 0; x < ruleW; x++ {
		col := spectrumAt(float64(x) / float64(ruleW-1))
		fmt.Fprintf(&b, "\x1b[1;38;2;%d;%d;%dm█", col[0], col[1], col[2])
	}
	b.WriteString("\x1b[0m\n\n") // 顶栏与 logo 之间留 1 行呼吸间距，避免两块实心 █ 粘连

	// ── 紧凑 logo（克莱因蓝 + 马蒂斯黄 Y）──
	logoLines := strings.Split(strings.Trim(geoyuanLogoNeon, "\n"), "\n")
	for _, line := range logoLines {
		for x, r := range []rune(line) {
			if r == ' ' {
				b.WriteRune(' ')
				continue
			}
			fg, _ := logoPixelColor(x)
			fmt.Fprintf(&b, "\x1b[1;38;2;%d;%d;%dm█", fg[0], fg[1], fg[2])
		}
		b.WriteString("\x1b[0m\n")
	}

	// slogan + meta
	b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(theme.KleinBlue).
		Render("◆ Card your life ◆"))
	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Foreground(cMuted).
		Render(buildMetaLine()))
	b.WriteString("\n")

	return b.String()
}

// buildMetaLine 构建 masthead 元信息行：网址 · 版权 · 版本 · 日期
func buildMetaLine() string {
	now := time.Now()
	return fmt.Sprintf("geoyuan.com · © %d · v%s · %s",
		now.Year(), appVersion, now.Format("2006-01-02"))
}

// renderHeroSlogan 放大版 slogan（欢迎页/主页）：霓虹渐变 tagline + 中文定位
func renderHeroSlogan(width int) string {
	if width <= 0 {
		return ""
	}
	tagline := "Card your life"
	subtitle := "把地理位置变成可拥有的永久数字资产"

	var b strings.Builder
	b.WriteString("  ")
	runes := []rune(tagline)
	for _, r := range runes {
		if r == ' ' {
			b.WriteRune(' ')
			continue
		}
		fmt.Fprintf(&b, "\x1b[1;38;2;%d;%d;%dm%c", kleinBlue[0], kleinBlue[1], kleinBlue[2], r)
	}
	b.WriteString("\x1b[0m\n")
	b.WriteString("  " + lipgloss.NewStyle().Foreground(cMuted).Render(subtitle) + "\n")
	return b.String()
}

// RenderLogo picks the richest complete asset that fits the terminal width.
func RenderLogo(width int) string {
	if width <= 0 {
		return ""
	}

	if maxLogoWidth(geoyuanLogoBraille)+logoWidthMargin <= width {
		return centerLogo(renderBrailleGradient(geoyuanLogoBraille), width)
	}
	if maxLogoWidth(geoyuanLogoFallback)+logoWidthMargin <= width {
		return centerLogo(geoyuanLogoFallback, width)
	}
	return renderCompactLogo(width)
}

func maxLogoWidth(logo string) int {
	width := 0
	for _, line := range strings.Split(logo, "\n") {
		if w := displayWidth(line); w > width {
			width = w
		}
	}
	return width
}

func centerLogo(logo string, termWidth int) string {
	if termWidth <= 0 {
		return ""
	}

	var b strings.Builder
	for _, raw := range strings.Split(logo, "\n") {
		line := trimLogoLine(raw)
		if line == "" {
			continue
		}
		lineWidth := displayWidth(line)
		if lineWidth > termWidth {
			line = ansi.Truncate(line, termWidth, "")
			lineWidth = displayWidth(line)
		}
		if lineWidth == 0 {
			continue
		}
		padding := (termWidth - lineWidth) / 2
		b.WriteString(strings.Repeat(" ", padding))
		b.WriteString(line)
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}

func renderCompactLogo(width int) string {
	text := "GEOYUAN"
	if width < displayWidth(text) {
		text = "GY"
		if width < displayWidth(text) {
			text = "G"
		}
	}
	return centerLogo(RainbowText(text), width)
}

// ═══════════════════════════════════════════════
//
//	🎨 主题色板（Earth-Tone · Geoyuan 地理主题）
//
// ═══════════════════════════════════════════════
// 地形绿 → 地质橙 → 矿物金 → 森林翠 → 河流青 → 海洋蓝 → 深海蓝
// 全部用 truecolor hex，fallback 256 色
var (
	// Earth primary
	cNeonPurple = lipgloss.Color("#3b82f6") // 主品牌蓝（海洋）
	cNeonPink   = lipgloss.Color("#1d4ed8") // 深海蓝（原霓虹粉）
	cNeonCyan   = lipgloss.Color("#06b6d4") // 河流青
	cNeonGreen  = lipgloss.Color("#22c55e") // 地形绿
	cNeonGold   = lipgloss.Color("#f59e0b") // 矿物金
	cNeonRed    = lipgloss.Color("#ef4444") // 警示红

	// Neutrals (dark terminal friendly)
	cText    = lipgloss.Color("#e2e8f0") // slate-200
	cMuted   = lipgloss.Color("#94a3b8") // slate-400
	cDim     = lipgloss.Color("#64748b") // slate-500
	cBorder  = lipgloss.Color("#475569") // slate-600
	cSurface = lipgloss.Color("#1e293b") // slate-800
)

// leftAccentBorder 左侧强调线边框（无右侧竖线、无上下边框的现代卡片风格）
var leftAccentBorder = lipgloss.Border{
	Left: "│",
}

// ═══════════════════════════════════════════════
//  🌈 Geoyuan ASCII Logo — 3 种风格 + 彩虹渐变
// ═══════════════════════════════════════════════

// geoyuanLogoBig 主 logo — 7 行高 × 56 列宽
// 100% 纯 ASCII（# + 空格）— 任何字体、任何终端下绝对显示一致
// （Braille / Halfblock 在某些字体下宽度渲染不一致 → 已弃用）
const geoyuanLogoBig = `
######  ######  ######  ##   ## ##   ## ######  ##   ##
 ##      ##   ## ##   ## ##   ## ##   ## ##   ## ##   ##
 ## #### ######  ######  ##   ## ##   ## ######  ## # ##
 ##  ##  ##   ## ##   ## ## # ## ##   ## ##   ## ### ###
 ######  ######  ######   ### ### ###### ##   ## ##   ##
     ##  ##                   ##      ##       ##   ##
  ###### ######  ######      ##      ##    ###### ######
`

// geoyuanLogoDohone 备选 — Dohone 风格下划线大字
const geoyuanLogoDohone = `
  ____           _                  _         
 / ___| ___   __| | ___   _ _ __   _| |_  ___ 
| |  _ / _ \ / _' |/ _ \ | '_ \ / _' | \ \/ / 
| |_| | (_) | (_| |  __/ | | | | (_| |  >  <  
 \____|\___/ \__,_|\___| |_| |_|\__,_| /_/\_\ 
`

// geoyuanLogoClassic 经典 block 字母 logo (6 行) — 保留用于小屏幕
const geoyuanLogoClassic = `
 ██████╗ ███████╗ ██╗   ██╗ ██████╗ ██╗   ██╗ ██████╗ ██╗   ██╗
 ██╔══██╗██╔════╝ ██║   ██║██╔═══██╗██║   ██║██╔═══██╗╚██╗ ██╔╝
 ██████╔╝█████╗   ██║   ██║██║   ██║██║   ██║██║   ██║ ╚████╔╝ 
 ██╔══██╗██╔══╝   ╚██╗ ██╔╝██║   ██║██║   ██║██║   ██║  ╚██╔╝  
 ██║  ██║███████╗  ╚████╔╝ ╚██████╔╝╚██████╔╝╚██████╔╝   ██║   
 ╚═╝  ╚═╝╚══════╝   ╚═══╝   ╚═════╝  ╚═════╝  ╚═════╝    ╚═╝   
`

// neonTagline 霓虹标语 (更长更有辨识度)
const neonTagline = `
   ◆ ◆ ◆    ♥    AI Team · SSH Recruitment Challenge    ♥    ◆ ◆ ◆
    ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓
`

// rainbowColors 大地色带（绿→橙→金→翠→青→蓝→深海 循环）
var rainbowColors = []lipgloss.Color{
	lipgloss.Color("#22c55e"), // 地形绿
	lipgloss.Color("#f97316"), // 地质橙
	lipgloss.Color("#f59e0b"), // 矿物金
	lipgloss.Color("#10b981"), // 森林翠
	lipgloss.Color("#06b6d4"), // 河流青
	lipgloss.Color("#3b82f6"), // 海洋蓝
	lipgloss.Color("#1d4ed8"), // 深海蓝
	lipgloss.Color("#22c55e"), // 地形绿(循环)
}

// ═══════════════════════════════════════════════
//  🔤 核心：逐字符彩虹渐变渲染
// ═══════════════════════════════════════════════

// rainbowChar 给单个 rune 上色
func rainbowChar(ch rune, idx int) string {
	if ch == ' ' || ch == '\n' {
		return string(ch)
	}
	c := rainbowColors[idx%len(rainbowColors)]
	return lipgloss.NewStyle().
		Foreground(c).
		Bold(true).
		Render(string(ch))
}

// RainbowText 给任意字符串做彩虹渐变（公共函数）
func RainbowText(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		b.WriteString(rainbowChar(r, i))
	}
	return b.String()
}

// RainbowBorder 渲染彩色边框顶/底
func RainbowBorder(width int, borderChar rune) string {
	var b strings.Builder
	for i := 0; i < width; i++ {
		c := rainbowColors[i%len(rainbowColors)]
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render(string(borderChar)))
	}
	return b.String()
}

// RenderRainbowLogo 渲染大尺寸 Geoyuan logo + 彩虹渐变（兼容旧调用）
func RenderRainbowLogo() string {
	return RenderGlowLogo()
}

// RenderGlowLogo 渲染嵌入式 GEOYUAN ANSI 像素字。
func RenderGlowLogo() string {
	return geoyuanLogoHalfblock
}

// RenderRegisterCard 注册表单卡 — 完整 wizard 样式
// username: 当前输入值, charCount: 已输入长度, maxLen: 最大长度
// hint: 校验错误提示（空=正常）
func RenderRegisterCard(username string, charCount, maxLen int, hint string) string {
	red := lipgloss.NewStyle().Foreground(cNeonRed).Bold(true)
	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)

	// label + 计数
	countColor := cNeonGreen
	if charCount > maxLen*3/4 {
		countColor = cNeonGold
	}
	if charCount >= maxLen {
		countColor = cNeonRed
	}
	countStr := lipgloss.NewStyle().Foreground(countColor).Bold(true).Render(fmt.Sprintf("%d/%d", charCount, maxLen))

	// placeholder
	placeholder := dim.Render("输入你的呼号...")
	if username != "" {
		placeholder = ""
	}

	// 字段下划线（根据 charCount 画）
	underline := cyan.Render(strings.Repeat("━", 32))

	content := strings.Join([]string{
		"",
		"  " + gold.Render("⚡  创建你的 GEOYUAN ID"),
		"",
		"  " + dim.Render("用户名"),
		"  " + underline + "  " + countStr,
		"",
		"  " + cyan.Render("> ") + username + placeholder,
		"",
	}, "\n")

	// 错误提示行
	if hint != "" {
		content += "\n  " + red.Render("✗  "+hint) + "\n"
	} else {
		content += "\n  " + dim.Render("💡  3-20 字 · 仅字母/数字/连字符") + "\n"
	}

	content += "\n  " + dim.Render("↵ 确认  ·  Esc 退出  ·  :redeem <token>")

	return lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(56).
		Render(content)
}

// RenderNeonTagline 渲染彩虹霓虹标语 + 分隔线
func RenderNeonTagline() string {
	lines := strings.Split(strings.TrimLeft(neonTagline, "\n"), "\n")
	var b strings.Builder

	// 标题行：◆ ◆ ◆ ♥ AI Team ...
	runes := []rune(lines[0])
	for i, r := range runes {
		b.WriteString(rainbowChar(r, i))
	}
	b.WriteString("\n")

	// 分隔线 ▓▓▓▓▓...
	if len(lines) > 1 {
		b.WriteString(RainbowBorder(len([]rune(lines[1])), '▓'))
		b.WriteString("\n")
	}

	return b.String()
}

// RenderGlowBox 用渐变边框渲染一个发光盒子
// content: 内部内容, width: 盒宽, colors: 边框颜色数组
func RenderGlowBox(content string, width int, colors []lipgloss.Color) string {
	if width < 20 {
		width = 40
	}
	border := lipgloss.ThickBorder()
	top := strings.Repeat(border.Top, width-2)
	bottom := strings.Repeat(border.Bottom, width-2)

	var b strings.Builder
	// 顶边框（渐变）
	for i, r := range []rune("╔" + top + "╗") {
		c := colors[i%len(colors)]
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render(string(r)))
	}
	b.WriteString("\n")

	// 内容行
	contentLines := strings.Split(content, "\n")
	for _, line := range contentLines {
		padded := line
		if len(line) < width-2 {
			padded = line + strings.Repeat(" ", width-2-len(line))
		}
		// 左边框
		b.WriteString(lipgloss.NewStyle().Foreground(colors[0]).Render(string(border.Left)))
		b.WriteString(padded)
		b.WriteString(lipgloss.NewStyle().Foreground(colors[len(colors)-1]).Render(string(border.Right)))
		b.WriteString("\n")
	}

	// 底边框（渐变）
	for i, r := range []rune("╚" + bottom + "╝") {
		c := colors[i%len(colors)]
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render(string(r)))
	}
	b.WriteString("\n")
	return b.String()
}

// RenderWelcomeCard 注册页主欢迎卡 — 用 lipgloss Border 保证渲染正确
func RenderWelcomeCard() string {
	// Geoyuan 彩虹高亮的描述
	line1 := "你已找到通往 " + RainbowText("Geoyuan") + " 的入口 —"

	content := strings.Join([]string{
		"",
		"  🛰️  欢迎，伙伴",
		"",
		"  " + line1,
		"  一个 AI 工程师和建设者的专属团队。",
		"",
		"  通过 AI 招聘测试，赢得你的席位。",
		"",
		"  💡  30 道题  ·  6 分钟  ·  80% 通过线",
	}, "\n")

	return lipgloss.NewStyle().
		Border(leftAccentBorder).
		BorderForeground(cNeonPurple).
		Padding(0, 2).
		Width(66).
		Render(content)
}

// padTo 把字符串（可能含 ANSI 序列）填充到指定显示宽度
func padTo(s string, width int) string {
	if padding := width - displayWidth(s); padding > 0 {
		return s + strings.Repeat(" ", padding)
	}
	return s
}

// runeWidth 返回单个 rune 的终端显示列宽（中文/emoji 等双宽字符为 2）。
func runeWidth(r rune) int {
	return ansi.StringWidth(string(r))
}

// runesWidth 累加一段 rune 的显示列宽。
func runesWidth(rs []rune) int {
	w := 0
	for _, r := range rs {
		w += runeWidth(r)
	}
	return w
}

// lastSpaceIndex 返回 rune 切片中最后一个空格的位置，无则 -1。
func lastSpaceIndex(rs []rune) int {
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i] == ' ' {
			return i
		}
	}
	return -1
}

// wrapLine 把单行文本按显示宽度换行，正确处理中文双宽字符。
// 优先在空格处断行；纯中文无空格时在字符边界硬断，保证任何一行都不超过 width 列。
func wrapLine(s string, width int) []string {
	rs := []rune(s)
	if len(rs) == 0 {
		return []string{""}
	}
	if width <= 0 {
		return []string{s}
	}

	var lines []string
	var line []rune
	lineW := 0
	lastSpace := -1 // 当前 line 内最后一个空格的位置

	for _, r := range rs {
		w := runeWidth(r)
		if lineW+w > width {
			if lastSpace >= 0 {
				// 断在最后一个空格：空格前进入本行，空格后的内容（含当前 r）转到下一行
				carry := append([]rune{}, line[lastSpace+1:]...)
				lines = append(lines, string(line[:lastSpace]))
				line = append(carry, r)
			} else {
				if len(line) == 0 {
					// 单字符即超宽（正常不会发生），兜底吞下
					line = append(line, r)
					lineW += w
					continue
				}
				lines = append(lines, string(line))
				line = append([]rune{}, r)
			}
			lineW = runesWidth(line)
			lastSpace = lastSpaceIndex(line)
			continue
		}
		line = append(line, r)
		lineW += w
		if r == ' ' {
			lastSpace = len(line) - 1
		}
	}

	if len(line) > 0 {
		lines = append(lines, string(line))
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

// wrapText 按显示宽度换行，多行输入逐行处理（保留段落换行）。
func wrapText(s string, width int) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		out = append(out, wrapLine(ln, width)...)
	}
	return out
}

// adaptiveCardWidth 响应式卡片内容区宽度（含 padding 左右各 2 列）。
// lipgloss 语义：Width(n) 是内容区宽度，最终卡片总宽 = n + 2（边框）。
// 因此此处保证 n + 2 ≤ termWidth，任何尺寸都不溢出。
func adaptiveCardWidth(termWidth int) int {
	if termWidth <= 12 {
		return termWidth
	}
	w := termWidth - 4 // 2 边框 + 2 滚动条余量
	if w > 72 {
		w = 72
	}
	if w < 40 {
		w = 40
	}
	if w+2 > termWidth {
		w = termWidth - 2
	}
	if w < 10 {
		w = 10
	}
	return w
}

// stripANSI 去掉 ANSI 转义序列。
func stripANSI(s string) string {
	return ansi.Strip(s)
}

// RenderCongratsPass 🏆 Geoyuan 专属通过画面 — 霓虹赛博风
func RenderCongratsPass(score, total int) string {
	pink := lipgloss.NewStyle().Foreground(cNeonPink).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	purple := lipgloss.NewStyle().Foreground(cNeonPurple).Bold(true)
	green := lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)

	var b strings.Builder
	b.WriteString(pink.Render("  ✨ 🎉 🌟 🏅 任务完成 🏅 🌟 🎉 ✨") + "\n\n")
	b.WriteString(purple.Render("  🌍 Geoyuan 准入认证通过") + "\n")
	b.WriteString(green.Render(fmt.Sprintf("  ✅ %d/%d AI 题库 · 区块链存证", score, total)) + "\n\n")
	b.WriteString(gold.Render("  🎴 铸造专属 Geo-Card · 绑定经纬度 · Polygon 链上") + "\n")
	b.WriteString(cyan.Render("  💬 私密聊天室解锁 · 全网 geo-peer 匹配") + "\n")
	b.WriteString(gold.Render("  💰 市场挂售 · 链上 P2P 交易") + "\n\n")
	b.WriteString(green.Render(fmt.Sprintf("  得分：%d / %d（%d%%）⚡ 通过 ≥ %d", score, total, score*100/total, PassThreshold)) + "\n\n")
	b.WriteString(cyan.Render("  下一步") + purple.Render("  ⏎ 进入主菜单 · 1 铸造 · 2 聊天 · 3 市场") + "\n")
	return b.String()
}

// RenderTryAgainFail 未通过画面 — 霓虹鼓励版（没有"不通过"，只有"还没"）（无边框，外层卡片统一包裹）
func RenderTryAgainFail(score, total int) string {
	red := lipgloss.NewStyle().Foreground(cNeonRed).Bold(true)
	cyan := lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	gold := lipgloss.NewStyle().Foreground(cNeonGold).Bold(true)
	dim := lipgloss.NewStyle().Foreground(cMuted)

	var b strings.Builder
	b.WriteString(red.Render("  🌊 还没通过，再试一次") + "\n\n")
	b.WriteString(cyan.Render(fmt.Sprintf("  得分：%d / %d（%d%%）⚡ 需要 ≥ %d / %d", score, total, score*100/total, PassThreshold, total)) + "\n\n")
	b.WriteString(gold.Render("  🔁 重连 ssh diliy.cn 再挑战一次") + "\n")
	b.WriteString(cyan.Render("  🧠 AI 每次动态生成 30 道新题") + "\n")
	b.WriteString(dim.Render("  💡 本地题库无限次练习 · 答案有解析") + "\n\n")
	b.WriteString(red.Render(fmt.Sprintf("  目标线：通过 ≥ %d / %d（%d%%）", PassThreshold, total, PassThreshold*100/total)) + "\n")
	return b.String()
}

// ═══════════════════════════════════════════════
//  🔧 Legacy Compat — app.go 引用的旧变量名
//  全部映射到新霓虹色
// ═══════════════════════════════════════════════

var (
	// 颜色别名 (backward compat — 大地色系)
	colorBrand     = cNeonPurple               // 主品牌海洋蓝
	colorBrandDark = lipgloss.Color("#1e40af") // 深蓝
	colorAccent    = cNeonCyan                 // 河流青
	colorGold      = cNeonGold                 // 矿物金
	colorSuccess   = cNeonGreen                // 地形绿
	colorDanger    = cNeonRed                  // 警示红
	colorWarn      = cNeonGold
	colorText      = cText
	colorMuted     = cMuted
	colorDim       = cDim
	colorBorder    = cBorder
	colorBorderSub = lipgloss.Color("#334155") // slate-700

	colorSelf   = cNeonCyan  // 河流青（自己的消息）
	colorOther  = cNeonGreen // 地形绿（别人的消息）
	colorDM     = cNeonGold  // 矿物金（私信）
	colorSystem = cDim

	// 样式别名 (backward compat) — 大地蓝主题
	styleLogo = lipgloss.NewStyle().Bold(true).Foreground(cNeonPurple).Padding(0, 1)

	styleHeader = lipgloss.NewStyle().Bold(true).Foreground(cNeonPurple).MarginBottom(1)

	styleHeaderBar = lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true) // 地形绿

	styleCard = lipgloss.NewStyle().
			Border(leftAccentBorder).
			BorderForeground(cBorder).
			Padding(1, 2).
			MarginBottom(1)

	styleCardAccent = lipgloss.NewStyle().
			Border(leftAccentBorder).
			BorderForeground(cNeonPurple).
			Padding(1, 2).
			MarginBottom(1)

	styleCardSuccess = lipgloss.NewStyle().
				Border(leftAccentBorder).
				BorderForeground(cNeonGreen).
				Padding(1, 2).
				MarginBottom(1)

	styleCardDanger = lipgloss.NewStyle().
			Border(leftAccentBorder).
			BorderForeground(cNeonRed).
			Padding(1, 2).
			MarginBottom(1)

	styleCenter = lipgloss.NewStyle().
			Align(lipgloss.Center).
			Width(80)

	styleHint = lipgloss.NewStyle().
			Foreground(cMuted).
			MarginTop(1).
			Faint(true)

	styleErr = lipgloss.NewStyle().
			Foreground(cNeonRed).
			Bold(true).
			MarginTop(1)

	styleSuccessText = lipgloss.NewStyle().
				Bold(true).
				Foreground(cNeonGreen)

	styleDangerText = lipgloss.NewStyle().
			Bold(true).
			Foreground(cNeonRed)

	styleCursor = lipgloss.NewStyle().
			Foreground(cNeonCyan).
			Bold(true)

	styleQuestion = lipgloss.NewStyle().
			Bold(true).
			Foreground(cNeonCyan)

	styleOption = lipgloss.NewStyle().
			Foreground(cText)

	styleOptionSelected = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#000000")).
				Background(cNeonCyan).
				Bold(true)

	styleMarkOK  = lipgloss.NewStyle().Bold(true).Foreground(cNeonGreen)
	styleMarkBad = lipgloss.NewStyle().Bold(true).Foreground(cNeonRed)
	styleExplain = lipgloss.NewStyle().Foreground(cMuted).PaddingLeft(4)

	styleOnlineChip  = lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	styleOfflineChip = lipgloss.NewStyle().Foreground(cDim)

	styleScoreBig = lipgloss.NewStyle().
			Bold(true).
			Foreground(cNeonGold).
			Align(lipgloss.Center)

	styleChatSelfR   = lipgloss.NewStyle().Foreground(cNeonCyan).Bold(true)
	styleChatOtherR  = lipgloss.NewStyle().Foreground(cNeonPurple).Bold(true)
	styleChatDMR     = lipgloss.NewStyle().Foreground(cNeonPink).Bold(true).Italic(true)
	styleChatSystemR = lipgloss.NewStyle().Foreground(cDim)
)

// RenderUserCard 已通过用户信息详情卡
func RenderUserCard(username, fp, ip string, approved bool, teamSize, totalAttempts int) string {
	status := "PENDING"
	statusColor := lipgloss.NewStyle().Foreground(cNeonRed).Bold(true)
	if approved {
		status = "APPROVED ✓"
		statusColor = lipgloss.NewStyle().Foreground(cNeonGreen).Bold(true)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("  👤  %s\n", username))
	sb.WriteString(fmt.Sprintf("     %s\n", statusColor.Render(status)))
	sb.WriteString(fmt.Sprintf("  🖥️  %s\n", ip))
	sb.WriteString(fmt.Sprintf("  🧬  %s...%s\n", fp[:8], fp[len(fp)-8:]))
	sb.WriteString(fmt.Sprintf("  🤝  Team: %d members\n", teamSize))
	sb.WriteString(fmt.Sprintf("  📊  Quiz attempts: %d\n", totalAttempts))
	return sb.String()
}
