// Package sshserver 基于 golang.org/x/crypto/ssh 实现 geoyuan 准入 SSH 服务。
//
// 设计要点：
//   - PublicKeyCallback 对任意公钥（含未知指纹）都放行，首次连接自动创建 Geoyuan ID。
//   - 会话成功后将 ssh channel 的 I/O 交给 bubbletea 跑地理元菜单 TUI。
//   - AI TEST 是独立的开发者团队准入功能，不是地理元卡片的使用门槛。
//   - host key 首次运行生成 ed25519 并持久化，重启复用。
package sshserver

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/crypto/ssh"

	"geoyuan.cn/ssh/internal/chat"
	"geoyuan.cn/ssh/internal/geo"
	"geoyuan.cn/ssh/internal/gyid"
	"geoyuan.cn/ssh/internal/questiongen"
	"geoyuan.cn/ssh/internal/store"
	"geoyuan.cn/ssh/internal/tui"
	"geoyuan.cn/ssh/internal/wallet"
)

// 资源保护参数：公网 22 端口会被扫描器高频连接，必须限流，
// 否则单机容易被大量空闲连接拖垮。
const (
	maxConcurrentConns = 16               // 同时处理的 TCP 连接上限（16 足够真实用户，扫描写进就拒）
	handshakeTimeout   = 10 * time.Second // 必须在该时间内完成握手（收紧）
	maxSessionDuration = 45 * time.Minute // 单次会话最长时长（缩短）
)

// Server 持有存储、AI 题目生成器、聊天中心、用户钱包服务、GyID 动态身份服务与监听地址
type Server struct {
	store     *store.Store
	generator *questiongen.Generator
	chatHub   *chat.Hub
	walletMgr *wallet.Manager
	gyidSvc   *gyid.Service
	addr      string
}

// New 构造 Server
func New(s *store.Store, gen *questiongen.Generator, chatHub *chat.Hub, walletMgr *wallet.Manager, gyidSvc *gyid.Service, addr string) *Server {
	return &Server{store: s, generator: gen, chatHub: chatHub, walletMgr: walletMgr, gyidSvc: gyidSvc, addr: addr}
}

// ListenAndServe 加载/生成 host key 并开始监听，阻塞直到出错。
func (s *Server) ListenAndServe(hostKeyPath string) error {
	signer, err := loadOrCreateHostKey(hostKeyPath)
	if err != nil {
		return fmt.Errorf("host key: %w", err)
	}

	config := &ssh.ServerConfig{
		// 允许任意公钥进入；身份由指纹自动创建，答题仅用于团队准入
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			fp := ssh.FingerprintSHA256(key)
			log.Printf("conn from %s user=%s fp=%s", conn.RemoteAddr(), conn.User(), fp[:16]+"...")
			return &ssh.Permissions{
				Extensions: map[string]string{"fp": fp},
			}, nil
		},
		// 不允许密码 / 键盘交互认证，只接受公钥
		NoClientAuth: false,
	}
	config.AddHostKey(signer)

	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.addr, err)
	}
	log.Printf("geoyuan ssh quiz listening on %s", s.addr)
	if s.generator != nil {
		log.Printf("AI question generator ready (model configured)")
	} else {
		log.Printf("AI question generator disabled (no API key), using fallback题库")
	}
	if s.chatHub != nil {
		log.Printf("chat hub ready")
	}

	sem := make(chan struct{}, maxConcurrentConns)
	for {
		nConn, err := ln.Accept()
		if err != nil {
			log.Printf("accept error: %v", err)
			continue
		}
		select {
		case sem <- struct{}{}:
			go func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("[panic] handleConn panic (remote=%s): %v", nConn.RemoteAddr(), r)
					}
					<-sem
				}()
				s.handleConn(nConn, config)
			}()
		default:
			// 超过上限直接拒绝，避免扫描器把连接池占满
			nConn.Close()
		}
	}
}

// handleConn 完成 SSH 握手并路由 session 通道
func (s *Server) handleConn(nConn net.Conn, config *ssh.ServerConfig) {
	defer nConn.Close()
	remoteAddr := nConn.RemoteAddr().String()

	// 握手阶段必须有超时，防止半开连接长期占用
	_ = nConn.SetDeadline(time.Now().Add(handshakeTimeout))
	conn, chans, reqs, err := ssh.NewServerConn(nConn, config)
	if err != nil {
		// 握手失败（无公钥、超时、版本不匹配等）直接断开，不记录
		return
	}
	defer conn.Close()
	_ = nConn.SetDeadline(time.Time{})

	// 丢弃连接级全局请求（keepalive 等）
	go ssh.DiscardRequests(reqs)

	// 一个连接只允许一个 session，其余拒绝
	sessionStarted := false
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			newChan.Reject(ssh.UnknownChannelType, "only session supported")
			continue
		}
		if sessionStarted {
			newChan.Reject(ssh.Prohibited, "only one session per connection")
			continue
		}
		sessionStarted = true
		ch, requests, err := newChan.Accept()
		if err != nil {
			log.Printf("accept channel: %v", err)
			continue
		}
		fp := ""
		if conn.Permissions != nil {
			fp = conn.Permissions.Extensions["fp"]
		}
		go s.handleSession(ch, requests, fp, remoteAddr)
	}
}

// ptyReq 解析 "pty-req" 请求载荷
type ptyReq struct {
	Term        string
	Width       uint32
	Height      uint32
	PixelWidth  uint32
	PixelHeight uint32
	Modes       string
}

// winChange 解析 "window-change" 请求载荷
type winChange struct {
	Width       uint32
	Height      uint32
	PixelWidth  uint32
	PixelHeight uint32
}

// handleSession 把 channel I/O 接入 bubbletea 运行 TUI
func (s *Server) handleSession(ch ssh.Channel, requests <-chan *ssh.Request, fp string, remoteAddr string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[panic] handleSession panic (remote=%s fp=%s): %v", remoteAddr, fp[:min(len(fp), 8)], r)
		}
		ch.Close()
	}()

	// 解析 remoteAddr → IP + 主机名（Reverse DNS，同步做一次，快的）
	ip, host := parseRemote(remoteAddr)

	// 异步补全主机名（如果一开始没有）— 带 recover 防 goroutine 泄漏
	if host == "" {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[panic] reverse dns goroutine: %v", r)
				}
			}()
			if h, err := net.LookupAddr(ip); err == nil && len(h) > 0 {
				// 只用于日志，不修改外层 host（避免 race）
				log.Printf("[dns] %s → %s", ip, h[0])
			}
		}()
	}

	// 🌍 查 IP 地理位置（带缓存 + 2s 超时，失败降级显示 IP）
	var geoLoc string
	if loc := geo.Resolve(ip); loc != nil {
		geoLoc = loc.Display()
	}
	log.Printf("conn from %s geo=%q host=%q", ip, geoLoc, host)

	// 首次连接自动生成 Geoyuan ID；答题状态只代表开发者团队准入。
	user, created, err := tui.EnsureUser(s.store, fp)
	if err != nil {
		log.Printf("ensure user by fp %s: %v", fp, err)
		io.WriteString(ch, "服务内部错误，请稍后重试。\r\n")
		return
	}
	if created {
		log.Printf("auto-created Geoyuan ID %s for fp %s", user.Username, fp[:min(len(fp), 12)])
	}

	// 🆔 GyID 动态身份：把服务器端可拿到的因子打包，算 GyID 并绑定
	if s.gyidSvc != nil {
		factors := []gyid.Factor{
			gyid.NewFactor("src_ip", ip),
			gyid.NewFactor("ssh_pubkey_fp", fp),
			gyid.NewFactor("hostname", host),
		}
		if u, err := s.gyidSvc.Verify(user.Username, user.ID, gyid.EntrySSH, factors); err == nil {
			log.Printf("[GyID] user=%s gyid=%s conf=%.2f new_binding=%v new_registry=%v challenge=%v",
				u.Username, u.GyID[:12], u.Confidence, u.NewBinding, u.NewRegistry, u.NeedChallenge)
		} else {
			log.Printf("[GyID] verify failed for user=%s: %v", user.Username, err)
		}
	}

	// 同步等待初始窗口尺寸（pty-req），保证首帧就用真实终端尺寸渲染，
	// 避免默认 80×24 在窄终端上的短暂溢出。无 pty 的客户端（如 exec）超时后回退默认值。
	termW, termH := 80, 24
waitPty:
	for {
		select {
		case req, ok := <-requests:
			if !ok {
				break waitPty
			}
			switch req.Type {
			case "pty-req":
				var pty ptyReq
				ssh.Unmarshal(req.Payload, &pty)
				if req.WantReply {
					req.Reply(true, nil)
				}
				if pty.Width > 0 && pty.Height > 0 {
					termW, termH = int(pty.Width), int(pty.Height)
				}
				break waitPty
			case "shell":
				if req.WantReply {
					req.Reply(true, nil)
				}
			default:
				// exec / env 等非交互请求一律拒绝或忽略
				if req.WantReply {
					req.Reply(false, nil)
				}
			}
		case <-time.After(500 * time.Millisecond):
			break waitPty
		}
	}

	model := tui.New(s.store, s.generator, fp, user, s.chatHub, s.walletMgr, ip, host, geoLoc)
	model.SetTermSize(termW, termH)
	log.Printf("[TUI] term=%s lang=%s termW=%d termH=%d", os.Getenv("TERM"), os.Getenv("LANG"), termW, termH)
	prog := tea.NewProgram(
		model,
		tea.WithInput(ch),
		tea.WithOutput(ch),
		tea.WithAltScreen(),       // 接管整个终端窗口 = 任何尺寸都"全屏"
		tea.WithMouseCellMotion(), // 捕获鼠标（含滚轮）：滚轮交给应用处理，终端不再滚动视口，避免 AltScreen 滚动与增量重绘错位产生的残影
	)

	// 限制单次会话时长，避免空闲/无人值守连接长期占用资源
	sessionTimer := time.AfterFunc(maxSessionDuration, prog.Quit)
	defer sessionTimer.Stop()

	// 在独立 goroutine 中处理剩余 channel 请求：shell / 窗口变化（带 recover 防泄漏）
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[panic] channel requests goroutine (remote=%s): %v", remoteAddr, r)
			}
		}()
		for req := range requests {
			switch req.Type {
			case "pty-req":
				var pty ptyReq
				ssh.Unmarshal(req.Payload, &pty)
				if req.WantReply {
					req.Reply(true, nil)
				}
				if pty.Width > 0 && pty.Height > 0 {
					prog.Send(tea.WindowSizeMsg{Width: int(pty.Width), Height: int(pty.Height)})
				}
			case "shell":
				if req.WantReply {
					req.Reply(true, nil)
				}
			case "window-change":
				var w winChange
				ssh.Unmarshal(req.Payload, &w)
				if w.Width > 0 && w.Height > 0 {
					prog.Send(tea.WindowSizeMsg{Width: int(w.Width), Height: int(w.Height)})
				}
				if req.WantReply {
					req.Reply(true, nil)
				}
			default:
				// exec 等非交互请求一律拒绝
				if req.WantReply {
					req.Reply(false, nil)
				}
			}
		}
	}()

	// 阻塞运行直到用户退出或断开
	if _, err := prog.Run(); err != nil {
		log.Printf("tui run error: %v", err)
	}

	// 通知客户端正常退出
	status := make([]byte, 4)
	binary.BigEndian.PutUint32(status, 0)
	ch.SendRequest("exit-status", false, status)
}

// loadOrCreateHostKey 加载已有的 ed25519 host key，不存在则生成并持久化。
func loadOrCreateHostKey(path string) (ssh.Signer, error) {
	if data, err := os.ReadFile(path); err == nil {
		return ssh.ParsePrivateKey(data)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519: %w", err)
	}

	block, err := ssh.MarshalPrivateKey(priv, "geoyuan-host-key")
	if err != nil {
		return nil, fmt.Errorf("marshal private key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, err
	}
	// 同时写一份公钥，便于运维核对指纹（失败不影响启动）
	if pubKey, err := ssh.NewPublicKey(pub); err == nil {
		authorized := ssh.MarshalAuthorizedKey(pubKey)
		_ = os.WriteFile(path+".pub", authorized, 0o644)
	}
	return ssh.NewSignerFromKey(priv)
}

// parseRemote 从 remoteAddr（形如 "1.2.3.4:5678" 或 "[::1]:1234"）中提取 IP 和尝试 Reverse DNS
func parseRemote(remoteAddr string) (ip, host string) {
	hostPort, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		ip = hostPort
	} else {
		ip = remoteAddr
	}
	// 快速做一次 Reverse DNS（带超时保护）
	addrs, err := net.LookupAddr(ip)
	if err == nil && len(addrs) > 0 {
		host = addrs[0]
	}
	return ip, host
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
