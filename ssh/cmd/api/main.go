// Command geoyuan-api 是 geoyuan 准入系统的 HTTP API 服务。
//
// 提供：
//   POST /api/quiz/questions    — 生成 AI 招募测试题目（动态）
//   POST /api/quiz/submit       — 提交答案，验证，生成 WebPass token
//   POST /api/auth/verify       — SSH 端用 WebPass token 换 approved 状态
//   GET  /api/health            — 健康检查
//   GET  /api/stats             — 统计数据（成员数等）
//
// 与 geoyuan-ssh 共享同一个 SQLite。
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"geoyuan.cn/ssh/internal/gyid"
	"geoyuan.cn/ssh/internal/questiongen"
	"geoyuan.cn/ssh/internal/questions"
	"geoyuan.cn/ssh/internal/store"
)

// ──────────── IP 限流 ────────────

type rateLimiter struct {
	mu       sync.Mutex
	visitors map[string][]time.Time
	window   time.Duration
	limit    int
}

func newRateLimiter(window time.Duration, limit int) *rateLimiter {
	return &rateLimiter{
		visitors: make(map[string][]time.Time),
		window:   window,
		limit:    limit,
	}
}

// allow 返回该 IP 是否还能再调用
func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rl.window)

	// 清理过期记录
	times := rl.visitors[ip]
	fresh := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			fresh = append(fresh, t)
		}
	}

	if len(fresh) >= rl.limit {
		rl.visitors[ip] = fresh
		return false
	}

	fresh = append(fresh, now)
	rl.visitors[ip] = fresh
	return true
}

// ──────────── 共享状态 ────────────

// validUsername 限制 username 字符集，避免引号/分号等进入日志或下游系统。
var validUsername = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)

type App struct {
	store           *store.Store
	generator       *questiongen.Generator
	gyidSvc         *gyid.Service
	jwtSvc          *gyid.JWTService
	challengeStore  *gyid.ChallengeStore

	// 预生成题库（10 套 × 30 题），优先从中抽取，省 API token
	questionBank [][]questions.Question
	bankMu       sync.Mutex
	bankIdx      int // 轮询索引

	// IP 限流：5 分钟内最多 20 次 /api/quiz/questions
	limiter *rateLimiter
}

// ──────────── context key（JWT 鉴权中间件注入 claims 用）────────────
type ctxKeySessionClaims struct{}

var sessionClaimsKey = ctxKeySessionClaims{}

// ──────────── 请求/响应类型 ────────────

type QuestionOut struct {
	ID      string   `json:"id"`
	Q       string   `json:"q"`
	Options []string `json:"options"`
	// 注意：答案不直接返回，前端用 hash 文本匹配
}

type QuestionsResp struct {
	Questions []QuestionOut `json:"questions"`
	SessionID string        `json:"session_id"`
}

type SubmitReq struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	SessionID   string `json:"session_id"`
	Answers     []int  `json:"answers"` // 用户选择的选项索引
}

type SubmitResp struct {
	Score     int    `json:"score"`
	Total     int    `json:"total"`
	Passed    bool   `json:"passed"`
	Token     string `json:"token,omitempty"`
	Message   string `json:"message,omitempty"`
}

type VerifyReq struct {
	Token              string `json:"token"`
	PubKeyFingerprint  string `json:"pubkey_fingerprint"`
}

type VerifyResp struct {
	Approved bool   `json:"approved"`
	Username string `json:"username"`
	Message  string `json:"message,omitempty"`
}

// session 缓存（map，进程内即可）
type cachedSession struct {
	Questions []questions.Question
	CreatedAt time.Time
}

// ──────────── CORS 中间件 ────────────

func cors(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Credentials", "false") // 通配符 origin + credentials 冲突
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

// requireAuth: JWT 验签中间件，验签成功后把 claims 注入 context
func (a *App) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenStr := r.Header.Get("Authorization")
		if strings.HasPrefix(tokenStr, "Bearer ") {
			tokenStr = tokenStr[7:]
		}
		if tokenStr == "" {
			// 也查 cookie（浏览器场景）
			if c, err := r.Cookie("gyid_token"); err == nil {
				tokenStr = c.Value
			}
		}
		if tokenStr == "" {
			writeErr(w, 401, "no session token")
			return
		}
		claims, err := a.jwtSvc.Verify(tokenStr)
		if err != nil {
			status := 401
			if err == gyid.ErrJWTExpired {
				status = 419
			}
			writeErr(w, status, "invalid session: "+err.Error())
			return
		}
		ctx := context.WithValue(r.Context(), sessionClaimsKey, claims)
		next(w, r.WithContext(ctx))
	}
}

// realRemoteIP 从请求中解析真实客户端 IP（X-Forwarded-For 优先）
func realRemoteIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		return strings.Split(fwd, ",")[0]
	}
	if xrip := r.Header.Get("X-Real-IP"); xrip != "" {
		return xrip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// ──────────── 路由处理 ────────────

func (a *App) handleQuestions(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "method not allowed")
		return
	}

	// 🔒 IP 限流
	ip := realRemoteIP(r)
	if !a.limiter.allow(ip) {
		log.Printf("[quiz] rate-limited ip=%s", ip)
		writeErr(w, 429, "too many requests, please retry in a few minutes")
		return
	}

	var qs []questions.Question

	// ── 策略 1：优先从预生成题库随机抽一套 ──
	a.bankMu.Lock()
	if len(a.questionBank) > 0 {
		a.bankIdx = (a.bankIdx + 1) % len(a.questionBank)
		bank := a.questionBank[a.bankIdx]
		// 如果这一套题目数 >= 请求数，直接截取
		if len(bank) >= 16 {
			qs = make([]questions.Question, 16)
			copy(qs, bank[:16])
		} else {
			qs = append(qs, bank...)
		}
	}
	a.bankMu.Unlock()

	// ── 策略 2：题库不够的话调 LLM 补充（仅当配了 API key）──
	if len(qs) < 16 && a.generator != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		need := 16 - len(qs)
		extra, err := a.generator.Generate(ctx, need)
		if err != nil {
			log.Printf("[quiz] ai supplement failed: %v", err)
		} else {
			qs = append(qs, extra...)
			log.Printf("[quiz] supplemented %d questions from LLM", len(extra))
		}
	}

	// ── 策略 3：还不够就用内置 fallback 补齐 ──
	if len(qs) < 16 {
		all := questions.All()
		for _, q := range all {
			if len(qs) >= 16 {
				break
			}
			qs = append(qs, q)
		}
	}

	// 生成 session id（简化：每次新的）
	sessionID := fmt.Sprintf("sess-%d", time.Now().UnixNano())

	out := make([]QuestionOut, len(qs))
	for i, q := range qs {
		out[i] = QuestionOut{
			ID:      fmt.Sprintf("q%d", i+1),
			Q:       q.Q,
			Options: q.Options[:],
		}
	}

	// 存入缓存（进程内，简化实现用全局 map）
	mu.Lock()
	sessions[sessionID] = cachedSession{Questions: qs, CreatedAt: time.Now()}
	mu.Unlock()

	writeJSON(w, 200, QuestionsResp{Questions: out, SessionID: sessionID})
}

func (a *App) handleSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "method not allowed")
		return
	}

	var req SubmitReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid body")
		return
	}

	if req.Username == "" || req.Email == "" {
		writeErr(w, 400, "username and email required")
		return
	}

	// 从 session 取题目
	mu.RLock()
	sess, ok := sessions[req.SessionID]
	mu.RUnlock()

	var score, total int
	var passed bool

	if ok {
		// AI 动态题目：后端直接验答案
		total = len(sess.Questions)
		for i, q := range sess.Questions {
			if i < len(req.Answers) && req.Answers[i] == q.Answer {
				score++
			}
		}
		passed = score*100/total >= 70 // ≥70% 通过
	} else {
		// Fallback：session 过期，信任前端传来的答案数（简化）
		total = len(req.Answers)
		score = 0 // session 丢了就不判分，让用户重试
		passed = false
	}

	if total == 0 {
		writeErr(w, 400, "session not found or expired, please retry")
		return
	}

	// 记录 WebPass
	token, err := a.store.CreateWebPass(req.Username, req.Email, score, total, passed)
	if err != nil {
		writeErr(w, 500, "failed to record result: "+err.Error())
		return
	}

	// 清理 session
	mu.Lock()
	delete(sessions, req.SessionID)
	mu.Unlock()

	resp := SubmitResp{Score: score, Total: total, Passed: passed}
	if passed {
		resp.Token = token
		resp.Message = "✓ 恭喜通过！复制下方 token，SSH 连接后可自动解锁聊天室。"
	} else {
		resp.Message = "未达通过线，欢迎重新尝试或直接 SSH 连接报名。"
	}

	writeJSON(w, 200, resp)
}

func (a *App) handleVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "method not allowed")
		return
	}

	var req VerifyReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid body")
		return
	}

	wp, err := a.store.GetWebPassByToken(req.Token)
	if err != nil || wp == nil || !wp.Passed {
		writeJSON(w, 200, VerifyResp{Approved: false, Message: "token invalid or not passed"})
		return
	}

	if wp.Used {
		writeJSON(w, 200, VerifyResp{Approved: true, Username: wp.Username, Message: "token already used, still approved"})
		return
	}

	// 标记 used
	if err := a.store.MarkWebPassUsed(req.Token); err != nil {
		log.Printf("mark web pass used: %v", err)
	}

	writeJSON(w, 200, VerifyResp{Approved: true, Username: wp.Username, Message: "verified from web pass"})
}

func (a *App) handleStats(w http.ResponseWriter, r *http.Request) {
	approved, _ := a.store.CountApproved()
	writeJSON(w, 200, map[string]any{
		"approved_members": approved,
	})
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

// ──────────── main ────────────

// 全局 session 缓存（简化实现，单机足够）
var (
	mu       sync.RWMutex
	sessions = map[string]cachedSession{}
)

func main() {
	addr := os.Getenv("GEOYUAN_API_ADDR")
	if addr == "" {
		addr = ":3000"
	}

	dataDir := "data"
	if env := os.Getenv("GEOYUAN_DATA_DIR"); env != "" {
		dataDir = env
	}

	st, err := store.Open(filepath.Join(dataDir, "geoyuan.db"))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 题目生成器
	cfg := questiongen.DefaultConfig()
	var gen *questiongen.Generator
	if cfg.APIKey != "" {
		gen = questiongen.New(cfg)
	}

	// 📚 加载预生成题库（内嵌 10 套 × 30 题）——省 API token
	qbank := questions.LoadBank()
	// 尝试从本地 dataDir 读更新的题库覆盖内嵌题库
	if localBank, err := questions.LoadBankFile(questions.BankPath()); err == nil && len(localBank) > 0 {
		qbank = localBank
		log.Printf("[questions] loaded local question bank: %d sets", len(qbank))
	} else {
		log.Printf("[questions] loaded embedded question bank: %d sets", len(qbank))
	}

	// 🛡️ IP 限流：5 分钟最多 20 次题目请求
	limiter := newRateLimiter(5*time.Minute, 20)

	// 🔐 GyID：共享 SSH 进程的 master key（同 dataDir 下的 gyid_master.key）
	// 如果环境变量 GEOYUAN_GYID_KEY 已设置，优先用它（部署时可强制指定）
	key, err := loadMasterKey(filepath.Join(dataDir, "gyid_master.key"))
	if err != nil {
		log.Fatalf("gyid master key: %v", err)
	}
	gyidSvc := gyid.NewService(key, st)
	jwtSvc := gyid.NewJWTService(key)
	challengeStore := gyid.NewChallengeStore(2 * time.Minute)
	log.Printf("GyID service ready (key_len=%d, entry=[web,mobile])", len(key))

	app := &App{
		store:          st,
		generator:      gen,
		gyidSvc:        gyidSvc,
		jwtSvc:         jwtSvc,
		challengeStore: challengeStore,
		questionBank:   qbank,
		bankIdx:        0, // 从第 0 套开始轮询
		limiter:        limiter,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", cors(handleHealth))
	mux.HandleFunc("/api/stats", cors(app.handleStats))
	mux.HandleFunc("/api/quiz/questions", cors(app.handleQuestions))
	mux.HandleFunc("/api/quiz/submit", cors(app.handleSubmit))
	mux.HandleFunc("/api/auth/verify", cors(app.handleVerify))

	// 🆔 GyID Phase 2 端点
	mux.HandleFunc("/api/v1/auth/gyid-init", cors(app.handleGyIDInit))
	mux.HandleFunc("/api/v1/auth/gyid-complete", cors(app.handleGyIDComplete))
	mux.HandleFunc("/api/v1/auth/me", cors(app.requireAuth(app.handleGyIDMe)))
	// 📱 GyID Phase 4 — 二维码设备邀请（新设备绑定到同一 username）
	mux.HandleFunc("/api/v1/auth/invite/accept", cors(app.requireAuth(app.handleInviteAccept)))
	// 🗑️ 设备管理：删除 binding
	mux.HandleFunc("/api/v1/auth/bindings/{id}", cors(app.requireAuth(app.handleDeleteBinding)))

	// 静态文件（如果需要）
	if err := os.MkdirAll("public", 0o755); err == nil {
		mux.Handle("/", http.FileServer(http.Dir("public")))
	}

	log.Printf("geoyuan api listening on %s", addr)
	if gen != nil {
		log.Printf("ai question generator enabled")
	}

	server := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 120 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

// ──────────── GyID Phase 2 实现 ────────────

// loadMasterKey 加载（或首次自动生成）GyID HMAC/JWT master key。
// 优先读环境变量 GEOYUAN_GYID_KEY（32 字节 hex），其次读文件；
// 文件也不存在时自动生成并持久化（0600 权限）。
// 这个 key 必须和 SSH 进程的 key 完全相同——否则同一用户跨入口算出不同 GyID。
func loadMasterKey(path string) ([]byte, error) {
	// 1. 环境变量优先
	if enc := os.Getenv("GEOYUAN_GYID_KEY"); enc != "" {
		if k := decodeKeyAny(enc); len(k) >= 16 {
			return padTo32(k), nil
		}
	}
	// 2. 文件读取
	if data, err := os.ReadFile(path); err == nil {
		raw := strings.TrimSpace(string(data))
		if k := decodeKeyAny(raw); len(k) >= 16 {
			return padTo32(k), nil
		}
		// 纯二进制（main.go 自动生成的就是 32 字节 raw binary）
		if len(raw) >= 16 {
			return padTo32([]byte(raw)), nil
		}
	}
	// 3. 自动生成（本地开发 / Docker 首次启动）
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("rand key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	log.Printf("GyID master key auto-generated → %s (请与 SSH 进程同步此文件)", path)
	return key, nil
}

func decodeKeyAny(s string) []byte {
	// hex
	if len(s) >= 32 && len(s)%2 == 0 {
		if b, err := hex.DecodeString(s); err == nil && len(b) >= 16 {
			return b
		}
	}
	// base64
	if strings.HasPrefix(s, "eyJ") || strings.HasPrefix(s, "Key-") {
		// 试 base64
	}
	return nil
}

func padTo32(b []byte) []byte {
	if len(b) >= 32 {
		return b[:32]
	}
	out := make([]byte, 32)
	copy(out[:len(b)], b)
	return out
}

// ──────────── POST /api/v1/auth/gyid-init ────────────
// 请求: {"username": "alice", "device_uuid": "optional-local-uuid"}
// 响应: {session_id, challenge, expires_in, need_invite, invite_token, invite_session_id, ...}
//
// 如果 username 已存在活跃 registry（Sam已在此用户名上登录过），新设备需要被邀请。
// 如果 username 从未被注册，新设备自动获得直接注册权（need_invite=false）。
func (a *App) handleGyIDInit(w http.ResponseWriter, r *http.Request) {
	log.Printf("[GyID][init] HIT handler username=%s", r.URL.String())
	if r.Method != "POST" {
		writeErr(w, 405, "method not allowed")
		return
	}

	var req struct {
		Username   string `json:"username"`
		DeviceUUID string `json:"device_uuid"` // 可选：客户端本地生成的设备标识
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" {
		writeErr(w, 400, "username required")
		return
	}

	username := strings.ToLower(strings.TrimSpace(req.Username))
	if len(username) < 2 || len(username) > 64 {
		writeErr(w, 400, "username must be 2–64 chars")
		return
	}
	if !validUsername.MatchString(username) {
		writeErr(w, 400, "username may only contain a-z, 0-9, dot, underscore, hyphen")
		return
	}

	// device_uuid 空的话生成一个占位（方便后续 invite 关联）
	if strings.TrimSpace(req.DeviceUUID) == "" {
		b := make([]byte, 8)
		rand.Read(b)
		req.DeviceUUID = "anon-" + hex.EncodeToString(b)
	}

	// 服务器端预录因子（challenge entry 里，客户端不能 spoof）
	serverIP := realRemoteIP(r)
	serverUA := truncateStr(r.UserAgent(), 120)

	entry := a.challengeStore.Create(username, serverIP, serverUA)

	// 检查 username 是否已注册 → 决定是否需要邀请
	needInvite := false
	var inviteToken, inviteSessionID string

	reg, _ := a.store.GetRegistry(username)
	if reg != nil {
		bindings, _ := a.store.ListBindingsForUser(username)
		hasActive := false
		for _, b := range bindings {
			if b.EntryType != "" {
				hasActive = true
				break
			}
		}

		if hasActive {
			// 已有活跃 binding — 检查当前 device_uuid 是否已经被邀请过（accept）
			// 同一设备（同 device_uuid）再次登录 → 跳过 invite（死锁修复）
			alreadyInvited := a.store.HasAcceptedInviteFor(username, req.DeviceUUID)
			log.Printf("[GyID][init] user=%s device=%s has_active_binding=true already_invited=%v",
				username, truncateStr(req.DeviceUUID, 16), alreadyInvited)

			if !alreadyInvited {
				needInvite = true
				inviteToken = newInviteToken()
				inviteSessionID = entry.SessionID

				// 写入 invite_pending（5 分钟有效）
				if _, err := a.store.CreateInvitePending(inviteToken, inviteSessionID, username, req.DeviceUUID, 5*time.Minute); err != nil {
					log.Printf("[GyID] invite_pending create failed: %v", err)
					writeErr(w, 500, "invite setup failed")
					return
				}
				log.Printf("[GyID][invite] pending token=%s session=%s user=%s device=%s",
					truncateStr(inviteToken, 12), inviteSessionID, username, truncateStr(req.DeviceUUID, 16))
			}
		}
	}

	resp := map[string]any{
		"session_id":       entry.SessionID,
		"challenge":        entry.Challenge,
		"expires_in":       120,
		"required_factors": []string{"browser_fp"},
		"optional_factors": []string{"gps", "photo_exif_gps", "device_uuid"},
		"entry_type":       "web",
		"need_invite":      needInvite,
	}
	if needInvite {
		resp["invite_token"] = inviteToken
		resp["invite_session_id"] = inviteSessionID
	}

	writeJSON(w, 200, resp)
}

// newInviteToken 生成 24 字节 base64url invite token
func newInviteToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b) // 32 chars, URL-safe
}

// ──────────── POST /api/v1/auth/gyid-complete ────────────
// 请求: {"session_id", "challenge", "username", "factors": {...}}
// 响应: {status, gyid, confidence, entry_type, factor_count,
//        new_binding, session_token, session_expires, need_challenge}
//
// 邀请码逻辑：
//   - username 已被注册 + 有 invite_pending 且已 accept → ✅ 正常绑定
//   - username 已被注册 + 无 invite_pending 或 pending 未 accept → 403 + need_invite=true
//   - username 从未注册 → ✅ 直接创建 registry（初始注册）
func (a *App) handleGyIDComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "method not allowed")
		return
	}

	var req struct {
		SessionID string            `json:"session_id"`
		Challenge string            `json:"challenge"`
		Username  string            `json:"username"`
		Factors   map[string]string `json:"factors"`
		EntryType string            `json:"entry_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid request body")
		return
	}

	if req.SessionID == "" || req.Challenge == "" || req.Username == "" {
		writeErr(w, 400, "session_id, challenge, username all required")
		return
	}

	// 根据客户端传来的 entry_type 选择入口类型
	entry := gyid.EntryWeb
	switch strings.ToLower(strings.TrimSpace(req.EntryType)) {
	case "mobile", "ios", "android":
		entry = gyid.EntryMobile
	case "web", "":
		entry = gyid.EntryWeb
	default:
		entry = gyid.EntryWeb
	}

	// 1. 校验 challenge（一次性，防重放）
	_, err := a.challengeStore.Consume(req.SessionID, req.Challenge, req.Username)
	if err != nil {
		switch {
		case err == gyid.ErrChallengeExpired:
			writeErr(w, 419, "challenge expired, please retry init")
		case err == gyid.ErrChallengeNotFound:
			writeErr(w, 401, "challenge not found or already used")
		case err == gyid.ErrChallengeMismatch:
			writeErr(w, 401, "challenge mismatch")
		case err == gyid.ErrUsernameMismatch:
			writeErr(w, 401, "username mismatch")
		default:
			writeErr(w, 500, err.Error())
		}
		return
	}

	// ════════════════════════════════════════════════════════════════
	// ★ 邀请码检查：username 已被注册的话，必须有已 accept 的 invite
	// ════════════════════════════════════════════════════════════════
	reg, _ := a.store.GetRegistry(req.Username)
	if reg != nil {
		// username 已被注册 — 新设备必须有邀请
		invite, _ := a.store.GetInviteBySession(req.SessionID)
		if invite == nil || invite.AcceptedAt == "" {
			log.Printf("[GyID][invite] BLOCKED user=%s session=%s reason=need_invite invite_present=%v accepted=%v",
				req.Username, req.SessionID, invite != nil, invite != nil && invite.AcceptedAt != "")
			inviteToken := ""
			if invite != nil {
				inviteToken = invite.InviteToken
			} else {
				// session 可能过期了——返回 null 让客户端重新 init
				inviteToken = ""
			}
			writeJSON(w, 403, map[string]any{
				"error":        "device invitation required",
				"need_invite":  true,
				"invite_token": inviteToken,
				"hint":         "请让已认证设备扫描新设备显示的二维码来授权",
			})
			return
		}
		// 安全：invite.username 必须等于请求里的 username
		if invite.Username != req.Username {
			log.Printf("[GyID][invite] BLOCKED user=%s invite.username=%s reason=username_mismatch",
				req.Username, invite.Username)
			writeErr(w, 403, "invite username mismatch")
			return
		}
		log.Printf("[GyID][invite] ACCEPTED user=%s session=%s accepted_by=%s",
			req.Username, req.SessionID, invite.AcceptedBy)
	}

	// 2. 合并服务器端因子 + 客户端因子
	factors := []gyid.Factor{
		gyid.NewFactor("src_ip", realRemoteIP(r)),
		gyid.NewFactor("os_kernel", truncateStr(r.UserAgent(), 120)),
	}
	for k, v := range req.Factors {
		factors = append(factors, gyid.NewFactor(k, strings.TrimSpace(v)))
	}

	// 3. 用共享的 GyID Service 算 GyID + 绑定 registry/binding
	result, err := a.gyidSvc.Verify(req.Username, 0, entry, factors)
	if err != nil {
		log.Printf("[GyID] verify failed for user=%s: %v", req.Username, err)
		writeErr(w, 500, "gyid verify failed: "+err.Error())
		return
	}

	// 4. 签发 JWT session token
	sessionToken, err := a.jwtSvc.Sign(result)
	if err != nil {
		log.Printf("[GyID] jwt sign failed: %v", err)
		writeErr(w, 500, "session token failed")
		return
	}

	log.Printf("[GyID][web] user=%s gyid=%s conf=%.2f factors=%d new_binding=%v new_registry=%v",
		result.Username, result.GyID[:12], result.Confidence, result.FactorCount,
		result.NewBinding, result.NewRegistry)

	writeJSON(w, 200, map[string]any{
		"status":          "ok",
		"gyid":            result.GyID,
		"confidence":      result.Confidence,
		"entry_type":      string(result.EntryType),
		"factor_count":    result.FactorCount,
		"new_binding":     result.NewBinding,
		"session_token":   sessionToken,
		"session_expires": 3600,
		"need_challenge":  result.NeedChallenge,
		"geoyuan_user_id": result.UserID,
	})
}

// ──────────── POST /api/v1/auth/invite/accept（需 JWT）────────────
// 已认证设备扫码后调这个端点，把 invite_token accept 掉
// 请求: {"invite_token": "<base64url>"}
// 安全：JWT username 必须等于 invite_pending.username
func (a *App) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	claims, _ := r.Context().Value(sessionClaimsKey).(*gyid.SessionClaims)
	if claims == nil {
		writeErr(w, 401, "no session")
		return
	}
	if r.Method != "POST" {
		writeErr(w, 405, "method not allowed")
		return
	}

	var req struct {
		InviteToken string `json:"invite_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.InviteToken) == "" {
		writeErr(w, 400, "invite_token required")
		return
	}

	token := strings.TrimSpace(req.InviteToken)
	invite, err := a.store.GetInviteByToken(token)
	if err != nil || invite == nil {
		writeErr(w, 404, "invite token not found or expired")
		return
	}

	// 安全：acceptor 的 username 必须等于 invite 的 username
	if invite.Username != claims.Username {
		log.Printf("[GyID][invite] FORBIDDEN acceptor=%s invite.username=%s token=%s",
			claims.Username, invite.Username, truncateStr(token, 12))
		writeErr(w, 403, "you can only accept invites for your own username")
		return
	}

	if invite.AcceptedAt != "" {
		writeErr(w, 409, "invite already accepted")
		return
	}

	if err := a.store.AcceptInvite(token, claims.Username); err != nil {
		log.Printf("[GyID][invite] accept failed: %v", err)
		writeErr(w, 500, "accept failed: "+err.Error())
		return
	}

	log.Printf("[GyID][invite] ACCEPTED token=%s session=%s user=%s",
		truncateStr(token, 12), invite.SessionID, claims.Username)

	writeJSON(w, 200, map[string]any{
		"status":    "ok",
		"username":  claims.Username,
		"session_id": invite.SessionID,
		"expires_at": invite.ExpiresAt,
		"message":   "设备邀请已接受，请在新设备上继续登录流程",
	})
}

// ──────────── DELETE /api/v1/auth/bindings/{id}（需 JWT）────────────
// 删除当前用户的某条 GyID binding
func (a *App) handleDeleteBinding(w http.ResponseWriter, r *http.Request) {
	claims, _ := r.Context().Value(sessionClaimsKey).(*gyid.SessionClaims)
	if claims == nil {
		writeErr(w, 401, "no session")
		return
	}
	if r.Method != "DELETE" {
		writeErr(w, 405, "method not allowed")
		return
	}

	// 从路径提取 {id} —— Go 1.22+ mux 会自动填 r.PathValue("id")
	idStr := r.PathValue("id")
	if idStr == "" {
		// 兼容：手工解析
		parts := strings.Split(r.URL.Path, "/")
		idStr = parts[len(parts)-1]
	}
	var id int64
	if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil || id <= 0 {
		writeErr(w, 400, "invalid binding id")
		return
	}

	affected, err := a.store.DeleteBinding(claims.Username, id)
	if err != nil {
		writeErr(w, 500, "delete failed: "+err.Error())
		return
	}
	if affected == 0 {
		writeErr(w, 404, "binding not found or not owned by you")
		return
	}

	log.Printf("[GyID][binding] DELETED user=%s binding_id=%d", claims.Username, id)
	writeJSON(w, 200, map[string]any{
		"status":     "ok",
		"binding_id": id,
		"username":   claims.Username,
	})
}

// ──────────── GET /api/v1/auth/me（需要 JWT）────────────
// 返回当前 session 对应的 GyID + 绑定信息列表
func (a *App) handleGyIDMe(w http.ResponseWriter, r *http.Request) {
	claims, _ := r.Context().Value(sessionClaimsKey).(*gyid.SessionClaims)
	if claims == nil {
		writeErr(w, 401, "no session")
		return
	}

	// 查用户所有已知 GyID 绑定
	bindings, err := a.store.ListBindingsForUser(claims.Username)
	if err != nil {
		writeErr(w, 500, "db error")
		return
	}
	bindingOut := make([]map[string]any, 0, len(bindings))
	for _, b := range bindings {
		bindingOut = append(bindingOut, map[string]any{
			"gyid":        b.GyID,
			"entry_type":  b.EntryType,
			"confidence":  b.Confidence,
			"factor_count": b.FactorCount,
			"first_seen":  b.FirstSeen,
			"last_seen":   b.LastSeen,
		})
	}

	writeJSON(w, 200, map[string]any{
		"username":  claims.Username,
		"gyid":      claims.GyID,
		"user_id":   claims.UserID,
		"entry":     claims.EntryType,
		"confidence": claims.Confidence,
		"bindings":  bindingOut,
	})
}

// ──────────── 小工具 ────────────
func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
