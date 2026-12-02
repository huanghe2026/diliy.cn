// Package questions 存放 geoyuan 准入测试题库。
//
// 30 道四选一技术综合题，覆盖：编程/算法、操作系统、网络、安全。
// Answer 为正确选项索引（0=A, 1=B, 2=C, 3=D）。
package questions

import (
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
)

//go:embed questionbank.json
var questionBankJSON []byte

// Question 一道选择题。
type Question struct {
	Q       string    // 题干
	Options [4]string // A/B/C/D
	Answer  int       // 正确选项索引 0-3
	Explain string    // 解析（结果页展示）
}

// All 返回全部题库（30 题）。调用方不应修改返回值。
func All() []Question { return all }

// LoadBank 返回预生成题库（10 套 × 30 题，每套可独立作为一次测试）。
// 解析失败时返回 nil，调用方应回退到 All()。
func LoadBank() [][]Question {
	var bank [][]Question
	if err := json.Unmarshal(questionBankJSON, &bank); err != nil {
		log.Printf("[questions] load question bank: %v", err)
		return nil
	}
	return bank
}

// BankPath 返回题库文件的本地路径（GEOYUAN_DATA_DIR/questionbank.json）。
// 用于 7 天再生成后的持久化存储；运行时优先读本地文件、回退内嵌题库。
func BankPath() string {
	dir := os.Getenv("GEOYUAN_DATA_DIR")
	if dir == "" {
		dir = "data"
	}
	return filepath.Join(dir, "questionbank.json")
}

// LoadBankFile 从本地文件读取题库（[][]Question）。
// 文件不存在或解析失败时返回 nil + error，调用方应回退到 LoadBank()。
func LoadBankFile(path string) ([][]Question, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var bank [][]Question
	if err := json.Unmarshal(data, &bank); err != nil {
		return nil, err
	}
	if len(bank) == 0 {
		return nil, errors.New("empty question bank")
	}
	return bank, nil
}

// SaveBankFile 把题库写入本地文件（带缩进，便于人工核对）。
func SaveBankFile(path string, bank [][]Question) error {
	data, err := json.MarshalIndent(bank, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

var all = []Question{
	// ───────── 编程 / 算法 / 数据结构 ─────────
	{
		Q:       "在 Go 中连续声明多个 defer 语句，它们的执行顺序是？",
		Options: [4]string{"先进先出（FIFO）", "后进先出（LIFO）", "随机顺序", "按声明顺序并行执行"},
		Answer:  1,
		Explain: "defer 语句在函数返回前执行，多个 defer 按 LIFO（后进先出）顺序被调用，类似栈。",
	},
	{
		Q:       "快速排序的平均时间复杂度和最坏时间复杂度分别是？",
		Options: [4]string{"O(n log n) / O(n²)", "O(n²) / O(n log n)", "O(n) / O(n log n)", "O(n log n) / O(n log n)"},
		Answer:  0,
		Explain: "快排平均为 O(n log n)；当每次选取的 pivot 都是极值（如已排序数组选首元素）时退化为 O(n²)。",
	},
	{
		Q:       "下列哪一项不是哈希表（散列表）常用的冲突解决方法？",
		Options: [4]string{"链地址法（拉链法）", "开放寻址法", "再哈希法", "平衡二叉搜索树"},
		Answer:  3,
		Explain: "平衡二叉搜索树是另一种数据结构，不是哈希冲突的解决方法；前三项才是。",
	},
	{
		Q:       "关于进程和线程，下列说法正确的是？",
		Options: [4]string{"线程之间不共享地址空间", "同一进程内的线程共享该进程的地址空间", "进程是 CPU 调度的最小单位", "线程切换比进程切换开销大"},
		Answer:  1,
		Explain: "线程是进程内的执行单元，共享进程的地址空间和资源；线程切换开销小于进程切换。",
	},
	{
		Q:       "SQL 注入漏洞产生的根本原因是？",
		Options: [4]string{"数据库版本过低", "把未转义的用户输入直接拼接到 SQL 语句中", "网络传输未加密", "表结构设计不合理"},
		Answer:  1,
		Explain: "用户输入被当作 SQL 代码执行是注入的根源，防御核心是参数化查询。",
	},
	{
		Q:       "关于 git merge 和 git rebase 的区别，正确的是？",
		Options: [4]string{"两者都会改写提交历史", "rebase 会重放提交从而改写历史，merge 保留分叉并生成合并提交", "merge 会改写提交历史，rebase 不会", "两者完全等价"},
		Answer:  1,
		Explain: "rebase 把提交移到新基底上重放，历史线性但被改写；merge 生成 merge commit 保留真实分叉。",
	},
	{
		Q:       "下列哪一项不属于产生死锁的四个必要条件？",
		Options: [4]string{"互斥条件", "占有并等待", "不可剥夺", "优先级反转"},
		Answer:  3,
		Explain: "死锁四条件：互斥、占有并等待、不可剥夺、循环等待。优先级反转是另一种调度问题。",
	},
	{
		Q:       "HTTP 状态码 304 表示什么？",
		Options: [4]string{"请求成功并返回新资源", "资源未被修改，客户端可继续使用本地缓存", "重定向到新地址", "服务器内部错误"},
		Answer:  1,
		Explain: "304 Not Modified：条件请求（If-None-Match/If-Modified-Since）命中，资源未变，不返回响应体，节省带宽。",
	},

	// ───────── 操作系统 ─────────
	{
		Q:       "虚拟内存的主要作用是？",
		Options: [4]string{"加快磁盘读写速度", "为每个进程提供独立且看似连续的大地址空间，并利用磁盘扩展可用内存", "减少 CPU 缓存命中率", "替代物理内存的全部功能"},
		Answer:  1,
		Explain: "虚拟内存通过分页/分段让进程拥有连续地址空间，把不活跃页换出到磁盘，实现内存隔离与超量使用。",
	},
	{
		Q:       "文件系统中的 inode 主要存储什么？",
		Options: [4]string{"文件的内容数据", "文件名", "文件的元数据（类型、大小、权限、时间戳、数据块指针等）", "目录层级结构"},
		Answer:  2,
		Explain: "inode 存元数据和数据块指针；文件名存放在目录项中，指向 inode 号。",
	},
	{
		Q:       "SIGKILL 与 SIGTERM 的关键区别是？",
		Options: [4]string{"SIGKILL 可被进程捕获并处理", "SIGTERM 不能被忽略", "SIGKILL 不能被捕获、阻塞或忽略，强制终止进程", "两者完全相同"},
		Answer:  2,
		Explain: "SIGTERM 可被捕获做清理；SIGKILL 由内核强制终止，进程无法拦截，无法清理资源。",
	},
	{
		Q:       "上下文切换（context switch）主要发生在什么状态？带来的典型开销是？",
		Options: [4]string{"用户态；无开销", "内核态；保存/恢复寄存器与地址空间，可能刷新 TLB", "磁盘态；等待 IO", "网络态；等待握手"},
		Answer:  1,
		Explain: "上下文切换在内核态完成，需保存恢复寄存器、切换页表/地址空间，常伴随 TLB 失效带来缓存开销。",
	},
	{
		Q:       "什么是僵尸进程（zombie）？",
		Options: [4]string{"已崩溃但还占内存的进程", "已结束但父进程尚未调用 wait() 回收其状态的子进程", "处于死循环的进程", "被 swap 到磁盘的进程"},
		Answer:  1,
		Explain: "子进程退出后保留退出状态等待父进程 wait；若父进程不回收，该进程表项残留即为僵尸。",
	},
	{
		Q:       "系统调用（system call）与普通库函数的根本区别是？",
		Options: [4]string{"系统调用一定更快", "系统调用会从用户态切换到内核态执行", "库函数不能访问硬件", "两者没有区别"},
		Answer:  1,
		Explain: "系统调用是内核暴露的接口，调用时触发 trap 从用户态进入内核态；库函数通常运行在用户态。",
	},
	{
		Q:       "mmap() 系统调用的核心作用是？",
		Options: [4]string{"创建新进程", "把文件或设备映射到进程的虚拟地址空间，像访问内存一样读写", "分配物理内存页", "关闭文件描述符"},
		Answer:  1,
		Explain: "mmap 建立文件到内存的映射，配合按需分页实现零拷贝读写，常用于大文件与共享内存。",
	},

	// ───────── 网络 ─────────
	{
		Q:       "TCP 建立连接的三次握手中，第二次握手报文的标志位是？",
		Options: [4]string{"SYN", "ACK", "SYN+ACK", "FIN+ACK"},
		Answer:  2,
		Explain: "第一次 SYN，第二次 SYN+ACK（确认收到并发起自己的同步），第三次 ACK。",
	},
	{
		Q:       "关于 TCP 和 UDP，下列说法错误的是？",
		Options: [4]string{"TCP 面向连接，UDP 无连接", "TCP 保证可靠与有序，UDP 不保证", "UDP 头部开销小于 TCP", "TCP 一定比 UDP 快"},
		Answer:  3,
		Explain: "UDP 无连接、无重传、头部小，通常延迟更低；TCP 因握手与重传机制开销更大，不一定更快。",
	},
	{
		Q:       "在 DNS 递归解析中，递归服务器（如本地 DNS）的行为是？",
		Options: [4]string{"只返回根服务器地址让客户端自己查", "代客户端完成从根到权威的逐级查询，返回最终结果", "只解析缓存中的记录", "直接转发到目标主机"},
		Answer:  1,
		Explain: "递归查询中服务器负责完整解析链路并返回最终 IP；迭代查询才是返回下一跳让客户端自己查。",
	},
	{
		Q:       "HTTP/2 相对 HTTP/1.1 的关键改进不包括？",
		Options: [4]string{"多路复用（一个连接并发多个流）", "头部压缩（HPACK）", "二进制分帧", "必须使用 UDP 传输"},
		Answer:  3,
		Explain: "HTTP/2 仍基于 TCP（h2），多路复用/头部压缩/二进制分帧是其核心改进；用 UDP 的是 HTTP/3。",
	},
	{
		Q:       "NAT（网络地址转换）最主要的作用是？",
		Options: [4]string{"加密网络流量", "让内网多台主机共享少量公网 IP 访问外网", "提高 DNS 解析速度", "压缩数据包"},
		Answer:  1,
		Explain: "NAT 把内网私有地址转换为公网地址，缓解 IPv4 地址耗尽，并隐藏内网拓扑。",
	},
	{
		Q:       "HTTPS 中 TLS 握手的主要目的是？",
		Options: [4]string{"建立 TCP 连接", "验证服务器身份并协商出对称加密密钥", "压缩网页内容", "解析域名"},
		Answer:  1,
		Explain: "TLS 握手完成证书校验、密钥交换（如 ECDHE），协商出会话对称密钥与加密套件，之后用其加密传输。",
	},
	{
		Q:       "IPv4 网段 192.168.1.0/24 中可分配给主机的地址数量是？",
		Options: [4]string{"256", "255", "254", "253"},
		Answer:  2,
		Explain: "/24 共 256 个地址，减去网络地址（.0）和广播地址（.255），可用主机 254 个。",
	},
	{
		Q:       "SYN flood 攻击利用了 TCP 的什么机制？",
		Options: [4]string{"拥塞窗口", "半连接队列（SYN backlog）", "滑动窗口", "快速重传"},
		Answer:  1,
		Explain: "攻击者发大量 SYN 但不回 ACK，服务器为每个半开连接分配资源并挂起，耗尽半连接队列，导致正常连接被拒。",
	},

	// ───────── 安全 ─────────
	{
		Q:       "关于对称加密与非对称加密，正确的是？",
		Options: [4]string{"对称加密用一对公私钥，速度慢", "非对称加密加解密用同一密钥", "对称加密加解密用同一密钥、速度快；非对称用公私钥对、可做密钥交换与签名", "非对称加密不能用于数字签名"},
		Answer:  2,
		Explain: "对称加密单密钥速度快适合大数据；非对称公私钥对用于密钥交换、身份认证与签名。",
	},
	{
		Q:       "下列哪一项不是密码学哈希函数应具备的特性？",
		Options: [4]string{"单向性（由哈希反推输入不可行）", "定长输出", "抗碰撞性", "可逆性（能解密还原原文）"},
		Answer:  3,
		Explain: "哈希函数是单向的，不可逆；可逆是加密的特征而非哈希。",
	},
	{
		Q:       "防御 SQL 注入最有效的做法是？",
		Options: [4]string{"把所有输入转成大写", "使用参数化查询 / 预编译语句", "禁用所有特殊字符", "对数据库连接加密"},
		Answer:  1,
		Explain: "参数化查询把数据与代码分离，输入永远是数据而不会被解析为 SQL，是防御注入的根。",
	},
	{
		Q:       "XSS 与 CSRF 的区别是？",
		Options: [4]string{"XSS 是跨站请求伪造，CSRF 是跨站脚本", "XSS 注入脚本在受害者浏览器执行；CSRF 诱导已登录用户向站点发起非本意请求", "两者是同一漏洞的不同名称", "XSS 只影响服务器，CSRF 只影响客户端"},
		Answer:  1,
		Explain: "XSS 把脚本注入页面在用户端执行（偷 cookie/操作）；CSRF 借用户已登录态伪造请求（如转账），不一定要脚本。",
	},
	{
		Q:       "安全设计中的「最小权限原则」是指？",
		Options: [4]string{"所有用户都给管理员权限以便操作", "主体只拥有完成其任务所必需的最小权限", "权限越小越安全，最好不给任何权限", "只在测试环境给权限"},
		Answer:  1,
		Explain: "最小权限：授予刚好够用的权限，降低被滥用或误操作的影响面。",
	},
	{
		Q:       "SSH 公钥认证的基本原理是？",
		Options: [4]string{"服务器用私钥加密，客户端用公钥解密", "客户端用自己的私钥对挑战签名，服务器用已登记的公钥验证签名", "双方共享同一密码", "客户端把私钥发给服务器校验"},
		Answer:  1,
		Explain: "客户端持有私钥并对服务器挑战做签名，服务器用 authorized_keys 中的公钥验证，私钥永不上传。",
	},
	{
		Q:       "在密码存储中加入「盐值（salt）」的主要目的是？",
		Options: [4]string{"让密码更短", "使相同密码产生不同哈希，抵御彩虹表与批量反查", "加快哈希计算速度", "实现可逆解密"},
		Answer:  1,
		Explain: "每用户随机 salt 后同密码哈希不同，且无法用预计算彩虹表一次破解多个用户。",
	},
}
