---
name: geoyuan-tui-header
description: Maintain the Geoyuan SSH TUI masthead, GEOYUAN block logo, rainbow rule, colors, and height tiers. Use for diliy.cn headbar/LOGO changes; load tui-header-responsive for overflow checks.
---

# Geoyuan TUI Header

维护 `diliy.cn` 的 Geoyuan SSH TUI 头部。先加载通用技能 `tui-header-responsive`，应用其中的帧预算、防滚屏残影、测试和 PTY 验证规则；本文件只记录 Geoyuan 的品牌约定与项目专属入口。

## 范围

- 只处理 `ssh/internal/tui` 的 SSH 头部，不处理网站 `src/components/Nav.astro`。
- 用户说 headbar / header / LOGO / 顶部装饰条 / 顶部彩虹条时，先根据截图确认当前高度档位，不要直接断定资源未生效。
- 视觉修改限定在用户指定元素。装饰条改色不应连带修改 LOGO 字形、品牌色或正文。
- 提交、部署、回滚使用项目的 `geoyuan-deploy` 技能。

## 品牌规范

- 默认主视觉是 **5 行 × 36 列实心 `█` GEOYUAN 像素字**，不是 Braille。
- LOGO 主色为克莱因蓝 `RGB(0,47,167)`；字母 Y 使用马蒂斯黄 `RGB(253,224,71)`。
- 顶部装饰条使用 `mastheadSpectrum` 的 9 个光谱色标和 `spectrumAt` 线性插值。当前为彩虹渐变，不要改回分段朱红，除非用户明确要求。
- 完整 masthead 当前为 9 行：彩虹条 1 + 呼吸空行 1 + LOGO 5 + slogan `◆ Card your life ◆` 1 + meta 1。
- 装饰条与 LOGO 之间的空行用于分隔两个都由实心块构成的视觉层，不要为了省一行擅自删除；空间不足时由高度档位整体省略装饰条和该空行。
- meta 为 `geoyuan.com · © year · version · date`，必须按宽度截断并保留 `geoyuan.com`。
- Braille `RenderLogo` 保留给其他历史 / 特殊路径；除非用户明确要求，不接入默认 masthead。

## 代码地图

- `styles.go`
  - `geoyuanLogoNeon`：默认方块 LOGO。
  - `logoPixelColor`：蓝 / 黄像素配色。
  - `mastheadSpectrum`、`spectrumAt`：彩虹色带。
  - `renderMasthead`：完整 9 行头部。
  - `renderKleinGlowLogo`：中等高度档 LOGO。
  - `renderCompactLogo`：单行 GEOYUAN，窄宽依次退化为 GY / G。
  - `buildMetaLine`：品牌 meta。
- `app.go`
  - `Model.headerBar`：主页面头部、高度档位、meta 和面包屑。
  - `Model.renderHeaderMeta`：meta 输出与宽度截断。
  - `Model.compactHeaderBar`：答题、结果、复盘使用的紧凑头部；不要与 `headerBarCompact` 混用。
  - `Model.activeHeaderBar`：当前 phase 的实际头部，供高度预算使用。
  - `Model.fitToTermHeight`：先压缩正文空行，再折叠正文。
  - `Model.View`：最终移除末尾换行。
  - `menuCols`：菜单响应式列数；`updateMenu` 与 `handleMouse` 必须共用。
- `server.go`：AltScreen 与 `WithMouseCellMotion`；滚轮事件在 TUI 内处理。
- `frame_height_test.go`、`header_unified_test.go`：帧高、宽度、品牌档位、LOGO 和帮助浮层回归。

## 当前高度档位

以 `Model.headerBar` 的实际代码为准：

| `termHeight` | Geoyuan 头部 |
|---|---|
| `>= 28` | 完整 masthead：彩虹条、空行、5 行 LOGO、slogan、meta |
| `24–27` | 5 行 LOGO + meta；省略装饰条、呼吸空行和 slogan |
| `< 24` | 单行 GEOYUAN + meta |

修改阈值或 masthead 行数时，同步更新注释、`TestHeaderLogoTierByHeight` 和帧高测试。不要因为单个页面内容超高就提高完整档阈值；先压缩正文空行，仍不足再折叠正文。

## 项目验证

在 `/home/huanghe/myweb/diliy.cn/ssh` 运行：

```bash
gofmt -w internal/tui/app.go internal/tui/styles.go internal/tui/frame_height_test.go internal/tui/header_unified_test.go
go vet ./...
go test -count=1 ./...
```

至少覆盖 `120x30`、`100x30`、`100x15`、`80x24` 和高度阈值 `27/28`。常见 `100x30` / `120x30` 下应同时看到彩虹条、呼吸空行、完整 LOGO、slogan、meta 和全部 7 个菜单项，不应出现“内容已折叠”。

活体检查时确认：

- 第 1 行为彩虹条，第 2 行为空行，第 3 行开始 LOGO；
- `geoyuan.com` 未被截掉；
- 多次滚轮 / 方向键重绘后，每个重试项或菜单项只出现一次；
- 线上验证必须退出旧 SSH 会话并重新连接。

提交时只暂存本次相关源码和测试；`.trae/skills/` 下的技能文件是否提交由用户单独决定，不与 TUI 样式改动混入同一 commit。
