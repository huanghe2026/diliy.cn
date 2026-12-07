// Package gyid 实现 Geoyuan 动态身份 ID。
//
// 核心理念：
//
//	GyID = HMAC-SHA256(server_master_key, canonical_input)[:16]
//
// 其中 canonical_input 由 username（唯一锚点）+ 动态因子集合
// （src_ip / ssh_pubkey_fp / hostname / gps 等）+ 域隔离盐拼接而成。
// 纯客户端即使拿到所有因子和用户名也算不出正确 GyID——HMAC
// 的 server_master_key 只存服务器端。
//
// 因子分类（Phase 1 只覆盖 SSH 入口）：
//
//	服务器端自证（最硬）：src_ip（TCP socket）, ssh_pubkey_fp（协议层）
//	SSH 可采集：         hostname（Reverse DNS）, os_kernel（uname 客户端报）
//	用户授权交互：        gps（TUI 里让用户输入一次经纬度，留空跳过）
//
// 设计要点：
//   - 任何因子可以缺失（权重在 confidence 里体现）
//   - 相同因子集合按字典序排列再拼接 → 消除顺序歧义
//   - Canonicalization：IP / GPS / MAC 统一格式，避免字符串表示差异
//   - HMAC-SHA256 抗长度扩展 + 抗碰撞；取前 16 字节 = 32 hex 字符足够短
//   - 版本号嵌入 canonical_input，将来升级可并排支持 v1/v2
//   - v2：移除 entry，同一设备跨入口得到同一 GyID（一个设备一个 ID）
package gyid

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"sort"
	"strings"
)

const (
	Version    = "GYID:v2"
	DomainSalt = "geoyuan.com"
	// 权重表（可在 Confidence 里调参）
)

// Factor 是单个身份因子的 key/value 对。
// value 为空字符串时表示该因子不可用/未授权，会被 canonicalize 阶段丢弃。
type Factor struct {
	Key   string
	Value string // 空 = 缺失
}

// Weights 每个因子对 confidence 的贡献权重（0~1 区间）。
var Weights = map[string]float64{
	"src_ip":        0.20,
	"ssh_pubkey_fp": 0.25,
	"hostname":      0.05,
	"os_kernel":     0.05,
	"gps":           0.10,
	"photo_exif_gps": 0.05, // Phase 1 不采集，占位
	"bssid":         0.05, // Phase 3 移动端，占位
	"browser_fp":    0.10, // Phase 2 Web，占位
	"device_check":  0.25, // Phase 3 Mobile，占位
	"device_id":     0.15, // Phase 3 Mobile，占位
	"webauthn_cred": 0.25, // Phase 2 Web，占位
}

const (
	ChallengeThreshold = 0.50 // 低于此 confidence 需要额外挑战
	AutoBindThreshold  = 0.70 // 高于此 confidence 自动绑定新 GyID
)

// EntryType 标识入口类型（影响 confidence 小加成）
type EntryType string

const (
	EntrySSH   EntryType = "ssh"
	EntryWeb   EntryType = "web"
	EntryMobile EntryType = "mobile"
)

// ComputeGyID 用 HMAC-SHA256 算 GyID。
// username 是身份锚点（必传），factors 是可用的动态因子。
// 返回 32 个十六进制字符。
func ComputeGyID(masterKey []byte, username string, entry EntryType, factors []Factor) (string, float64) {
	canonical := canonicalizeInput(username, factors)

	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte(canonical))
	digest := mac.Sum(nil)

	gyid := hex.EncodeToString(digest[:16]) // 前 16 字节 = 32 hex 字符
	confidence := computeConfidence(entry, factors)
	return gyid, confidence
}

// canonicalizeInput 把所有输入归一化成 canonical string。
// 格式: "GYID:v2|u=<username>|f=<sorted factors>|d=geoyuan.com"
// entry 不参与哈希：同一个设备从 SSH / Web / Mobile 进入都应得到同一个 GyID。
func canonicalizeInput(username string, factors []Factor) string {
	username = strings.ToLower(strings.TrimSpace(username))
	cleanFactors := make([]Factor, 0, len(factors))
	for _, f := range factors {
		if f.Value == "" {
			continue
		}
		cleanFactors = append(cleanFactors, Factor{
			Key:   strings.ToLower(strings.TrimSpace(f.Key)),
			Value: canonicalizeValue(f.Key, f.Value),
		})
	}

	// 字典序排列 key
	sort.Slice(cleanFactors, func(i, j int) bool {
		return cleanFactors[i].Key < cleanFactors[j].Key
	})

	var parts []string
	for _, f := range cleanFactors {
		parts = append(parts, f.Key+"="+f.Value)
	}

	return Version + "|u=" + username + "|f=" + strings.Join(parts, ",") + "|d=" + DomainSalt
}

// canonicalizeValue 把不同类型因子的 value 统一格式，
// 避免 "192.168.01.10" vs "192.168.1.10" 这类字符串表示差异产生不同 hash。
func canonicalizeValue(key, val string) string {
	val = strings.TrimSpace(val)
	switch key {
	case "src_ip":
		return canonicalizeIPv4(val)
	case "ssh_pubkey_fp":
		return strings.ToLower(val)
	case "gps":
		return canonicalizeGPS(val)
	case "hostname", "os_kernel":
		return strings.ToLower(val)
	default:
		return strings.ToLower(val)
	}
}

// canonicalizeIPv4 把带前导零或 IPv4-in-IPv6 的 IP 统一成标准 dotted decimal。
// 纯字符串处理，不依赖 net.ParseIP 的宽容度。
func canonicalizeIPv4(val string) string {
	// 先尝试 net.ParseIP（能处理 IPv4-mapped-IPv6 等）
	if ip := net.ParseIP(val); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
		// 纯 IPv6: 保留规范化形式
		return ip.String()
	}
	// ParseIP 失败：手动处理 dotted decimal 的前导零
	hostPort, _, _ := net.SplitHostPort(val)
	if hostPort != "" && hostPort != val {
		val = hostPort
	}
	parts := strings.Split(val, ".")
	if len(parts) != 4 {
		return val // 不是 IPv4 就原样返回
	}
	out := make([]string, 0, 4)
	for _, p := range parts {
		p = strings.TrimLeft(p, "0")
		if p == "" {
			p = "0"
		}
		out = append(out, p)
	}
	return strings.Join(out, ".")
}

// canonicalizeGPS 把经纬度统一截断到 4 位小数（≈11m 精度），
// 用字符串截断而非 %04f 四舍五入，避免 120.15519 → 120.1552 这种微小抖动。
func canonicalizeGPS(val string) string {
	val = strings.ReplaceAll(val, " ", "")
	parts := strings.Split(val, ",")
	if len(parts) != 2 {
		return val
	}
	lat, lng := parts[0], parts[1]
	return truncateDec(lat, 4) + "," + truncateDec(lng, 4)
}

// truncateDec 把数字字符串截断到 n 位小数。
func truncateDec(s string, n int) string {
	// 处理负号
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign = "-"
		s = s[1:]
	}
	dot := strings.IndexByte(s, '.')
	if dot < 0 {
		return sign + s
	}
	intPart := s[:dot]
	fracPart := s[dot+1:]
	if len(fracPart) >= n {
		fracPart = fracPart[:n]
	} else {
		fracPart += strings.Repeat("0", n-len(fracPart))
	}
	return sign + intPart + "." + fracPart
}

// computeConfidence 根据当前可用因子 + 入口类型打分（0.0 ~ 1.0）。
func computeConfidence(entry EntryType, factors []Factor) float64 {
	score := 0.0
	for _, f := range factors {
		if f.Value == "" {
			continue
		}
		if w, ok := Weights[f.Key]; ok {
			score += w
		}
	}
	// Entry bonus: SSH/Web/Mobile 入口自带 src_ip（服务器自证），额外 +0.05
	if entry == EntrySSH || entry == EntryWeb || entry == EntryMobile {
		score += 0.05
	}
	if score > 1.0 {
		score = 1.0
	}
	return score
}

// NewFactor 便捷构造
func NewFactor(key, value string) Factor { return Factor{Key: key, Value: value} }
