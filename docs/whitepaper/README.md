---
title: "GyID — 基于上下文 HMAC 的动态身份识别方案（v2）"
layout: default
---

# GyID — 基于上下文 HMAC 的动态身份识别方案

**技术白皮书 v2.0 · 2026 年 12 月**

> **摘要。** 密码——互联网四十年的主流身份验证原语——在 AI 驱动的凭证猜测攻击面前暴露出结构性脆弱性。当代无密码标准（FIDO2/WebAuthn、Passkeys）通过硬件绑定的抗钓鱼认证解决了 Web 场景的问题，但其刚性的注册流程、硬件依赖和域绑定约束限制了在 SSH、移动端、匿名及多入口场景下的适用性。本文提出 **GyID（Geoyuan Identity）**——一种不依赖密码的动态身份识别范式，将认证建模为"呈现一组连贯的上下文因子"而非"证明一个秘密"。GyID 的身份计算公式为 `HMAC-SHA256(K, "GYID:v2|u=<用户名>|f=<规范化因子>")[:16]`，在服务端主密钥、用户名和因子集保持稳定的前提下，产出确定性的 128 位身份指纹。因子可以缺失、错配或降级——登录永不阻塞，只有**置信度分数**随之降低。该方案支持三种入口形态（SSH、Web、移动端），共享同一 HMAC 密钥与同一用户名锚点，确保同一物理设备跨入口得到相同 GyID。本文阐述密码学设计、规范化规则、置信度加权模型、三入口架构，基于 STRIDE 的安全分析，与 FIDO2/Passkeys/OAuth/生物识别的结构化对比，以及一套在公网服务器上部署的开源实现的完整生产证据链。

**关键词：** 上下文认证、动态身份、HMAC-SHA256、因子规范化、置信度加权认证、无密码、SSH 认证、隐式认证。

---

## 目录

1. [1 引言](#1-引言)
2. [2 相关工作与范式转移](#2-相关工作与范式转移)
3. [3 GyID v2 设计](#3-gyid-v2-设计)
4. [4 三入口架构](#4-三入口架构)
5. [5 STRIDE 安全分析](#5-stride-安全分析)
6. [6 与认证标准的对比](#6-与认证标准的对比)
7. [7 生产实现与评估](#7-生产实现与评估)
8. [8 局限与路线图](#8-局限与路线图)
9. [参考文献](#参考文献)
10. [附录 A · 规范化规范](#附录-a--规范化规范)
11. [附录 B · 许可证声明](#附录-b--许可证声明)

---

## 1 引言

### 1.1 密码的结构性失败

"口令"（watchword）作为认证原语可追溯至罗马军团的夜间哨岗制度——只有知道当日更换口令的人才能进入军营 [1]。在二十世纪数字化之后，其基本逻辑始终未变：

> **认证 = 证明你知道某个不应该被别人知道的字符串。**

这一不变量自诞生之日起就与两大张力共存：（1）密码越长越复杂，越难记忆；（2）密码的使用范围越广，越容易受到凭证填充与泄露扩散的威胁。这两点并非实现 bug——它们是任何秘密知识范式的固有属性 [1]。

### 1.2 AI 驱动的凭证猜测

传统密码破解技术（基于规则的掩码、彩虹表、GPU 加速的 Hashcat）已有充分记录。但近年的学术进展将这一威胁提升至新的量级：

- **PASSLLM（USENIX Security 2025）** [2] 用 Low-Rank Adaptation（LoRA）在泄露凭证语料库上微调大语言模型，仅需从用户的 email、名字、生日等个人资料信息出发，即可为单个用户生成约 1,000 个候选密码，命中率显著高于传统规则方法。蒸馏后的模型速度再提升 11.5 倍。
- **FEPGuesser（IEEE 2025）** [3] 将预训练语言模型与变分自编码器（VAE）结合，首次论证了参数高效微调即可同时捕捉密码的语义结构与统计结构。
- **PassGAN 系列模型** 直接学习人类密码的分布模式，在数十亿条泄露凭证上训练，不依赖语言模型的"生成能力"——攻击者不需要比你更聪明，只需要见过足够多的你这种人 [4]。

Verizon 2024 数据泄露调查报告 [5] 显示：**80% 的泄露事件可追溯至弱密码或被盗凭证**。AI 驱动的攻击正在推高这一比例，同时拉低攻击者成本。

### 1.3 NIST 的正式讣告

NIST SP 800-63B-4（数字身份指南 · 认证部分，2025 年 7 月）[6] 做出三个意义深远的决策：

1. **不再推荐强制字符复杂度**。NIST 明确表示，除非有泄露证据，否则不应强制大小写/数字/符号混合，也不应强制定期更换密码。
2. **单因子密码最小长度从 8 提升至 15 字符**。
3. **抗钓鱼认证器（FIDO2/Passkeys）为 AAL2 及以上的必选方案**。短信 OTP 不再满足 AAL2。

政府标准已经不再相信密码能独立承担认证任务。

### 1.4 FIDO2/Passkeys 的结构性盲区

FIDO2/WebAuthn [7] 及其面向消费者的部署 Passkeys 是当前最成熟的无密码替代方案。其设计目标是为 Web 金融级交易提供强抗钓鱼认证，但存在若干结构性盲区：

| 场景 | FIDO2/Passkeys 的行为 |
|---|---|
| 新设备首次登录 | 需要额外的带外注册流程（邮件/短信/二维码配对） |
| SSH / 命令行 | 无原生 WebAuthn 绑定，需要 YubiKey 等硬件令牌 |
| 匿名/临时身份 | 要求显式注册，不存在"预注册之外的人也能被认证"的路径 |
| 设备丢失 | 多设备 Passkey 同步带来隐私暴露风险；硬件密钥丢失需要结构化恢复流程 |
| 低互信依赖方 | 每个 Relying Party 都必须正确实现域绑定——实现错误等于失去抗钓鱼能力 |

这些并非 FIDO2 的 bug，而是其显式设计取舍。当我们要解决的问题是"任何设备、任何入口、任何时候都能识别出同一个人"时，需要一个**不同的身份范式**。

---

## 2 相关工作与范式转移

### 2.1 传统认证因子分类

NIST SP 800-63B 与 ISO/IEC 9798-1 [6][8] 将认证因子分为三类：

| 因子类 | 示例 | 失效模式 |
|---|---|---|
| **你知道的** | 密码、PIN、安全问题 | 可被遗忘、窃取、AI 推断 |
| **你拥有的** | 手机、硬件密钥、X.509 证书 | 可被丢失、窃取、克隆 |
| **你是** | 指纹、人脸、DNA | 被破坏后不可撤销；单一信号不足以认证 |

这一分类的局限性在于，每一类都被建模为**刚性阈值**：因子必须存在、必须正确、必须保密。任何因子失效，认证即完全失败。

### 2.2 隐式认证与上下文认证

学术界关于**隐式认证**（从被动行为信号推导身份）的研究可追溯至 2010 年代初（击键动力学、步态识别、触摸屏行为等）。**上下文认证**在此基础上引入环境信号：

- ConSec（Sensors 2021）[9] 提出基于位置敏感数据的连续认证，但未指定密码学绑定机制。
- PrivLocAuth（Electronics 2025）[10] 使用零知识证明进行面向无人机的跨域位置感知认证，其 ZKP 构造计算较重，不适合轻量级客户端库。
- RIS-CLA（IEEE S&P 2026）[11] 重新审视基于信道状态信息（CSI）的连续位置认证，精度可达亚米级，但需要受控射频环境。

这些方案均未解决 GyID 所针对的多入口、跨渠道身份统一问题。

### 2.3 GyID 的范式："现在的你"

GyID 引入第四类身份信号——**动态上下文身份**——它具有：

- **确定性**：相同 HMAC 密钥 + 相同用户名 + 相同规范化因子集，永远得到相同的 GyID。
- **无秘密属性**：因子本身不是秘密。GPS 坐标、浏览器指纹、设备 ID、SSH 公钥指纹——均不以保密性为设计前提。
- **因子集容差**：缺失或错配的因子永不阻塞认证。它们只降低**置信度分数**，身份永不消失。
- **入口无关性**：SSH/Web/Mobile 入口在底层设备与环境相同时产生相同 GyID。

```
传统：  认证 = 验证(secret)                   → 二元结果：过或不过
GyID：  认证 = HMAC(K, username, [factors])   → 连续置信度分数
```

入口无关性是一个显式设计决策："我"在不同入口下是同一个人。如果 entry 类型进入哈希，同一人跨入口会得到不同 GyID，违背"设备+因子定义身份，入口只做记录"的原则。

---

## 3 GyID v2 设计

### 3.1 核心公式

GyID v2（2026 年 12 月 8 日起生效）：

```
canonical_string = "GYID:v2|u=<username>|f=<sorted(factor_k=v pairs)>"
GyID = HMAC-SHA256(master_key, canonical_string)[:16]
     = 128 位输出，以 32 个十六进制字符表示
```

**entry 类型（SSH/Web/Mobile）不参与哈希**。它仅作为服务端元数据记录，并用于置信度加权调整。

### 3.2 密码学选型：HMAC-SHA256

选择 HMAC-SHA256 作为 GyID 构造的核心理由：

| 属性 | 依据 |
|---|---|
| **确定性** | 相同密钥 + 相同消息 → 相同输出——跨会话稳定身份的必要条件 |
| **带密钥的 MAC，而非普通哈希** | 纯 SHA-256 对公开因子会产出可被任何人计算的值。HMAC 将输出绑定到服务端秘密密钥，使离线推导 GyID 在密钥泄露前不可行 |
| **SHA-256 安全性** | 提供 128 位碰撞抗性和 256 位原像抗性。对于 HMAC，有效安全性由 `min(key_length, output_length)` 限定——256 位密钥 → 128 位安全强度（我们截断至 128 位输出） |
| **截断安全性** | 将 HMAC-SHA256 截断至 128 位不会削弱 HMAC 的密码学安全性（参见 NIST SP 800-107，"HMAC Security for Truncated Outputs"）。它缩小了在线猜测攻击的搜索空间，但 GyID 因子（设备指纹、GPS 等）聚合后已提供超过 128 位熵，使纯 GyID 猜测不可行 |
| **每次登录不引入随机性** | 这是关键：GyID 必须在相同设备 + 相同环境下跨会话稳定。带随机数的 MAC 构造（如 KMAC 带随机域分离）会破坏稳定性要求 |

已评估并排除的备选方案：

- **KMAC-256**：更现代，但 NIST SP 800-185 于 2024 年才定稿，部署经验少于 HMAC-SHA256 二十年生产验证。
- **Poly1305**：消息认证码，需 nonce，专为一次性完整性设计，不适于确定性身份推导。
- **ECDSA / Ed25519 签名**：非对称，（除非 RFC 6979）非确定性，且在资源受限的移动设备上计算较重。

### 3.3 因子规范化

规范化是 GyID 设计中最易错、安全关键性最高的组件。若无规范化，语义等价的因子值（"192.168.001.010" vs "192.168.1.10"；"-37.812399" vs "-37.812340"）会产出不同哈希。实现函数 `canonicalizeFactors()` 强制执行附录 A 中的规则。

| 因子 | 规则 | 依据 |
|---|---|---|
| IPv4 地址 | 手动去除各字节前导零 | Go 的 `net.ParseIP()` 对带前导零但等价的 IPv4 可能返回 nil |
| GPS 坐标 | 字符串截断至 4 位小数；**不使用 `%04f` 四舍五入** | 截断（向下或向上）消除 GPS 信号的自然微抖动；在 4 位小数处四舍五入会在边界值处引发哈希跳变 |
| SSH 公钥指纹 | 小写 + 冒号分隔 | 匹配 OpenSSH 协议输出格式 `sha256:aA:BB:cc:...` |

GPS 截断至 4 位小数 ≈ 11 米精度——对人类位置识别足够，同时能抵抗消费级 GPS 的自然漂移（典型 5-15 米）。

### 3.4 置信度加权

各因子对身份唯一性的贡献不同。权重反映密码学强度与可观测性：

| 因子 | 权重 | 类别 | 来源 |
|---|---|---|---|
| `ssh_pubkey_fp` | 0.25 | 协议层 | SSH 公钥协商（私钥秘密） |
| `device_check`（iOS） | 0.25 | 硬件 | Apple DCAppAttest |
| `webauthn_cred` | 0.25 | 硬件 | FIDO2 凭证断言 |
| `device_id`（Android） | 0.15 | 设备 | ANDROID_ID / IDFV |
| `src_ip` | 0.20 | 网络 | TCP 连接 / `X-Forwarded-For` |
| `browser_fp` | 0.10 | 设备 | Canvas + WebGL + Screen + UA + 时区 合成 SHA-256 |
| `gps` | 0.10 | 环境 | `navigator.geolocation` |
| `photo_exif_gps` | 0.05 | 环境 | 相册 EXIF 元数据 |
| 入口加成 | +0.05 | — | 三入口自证因子较多 |

最终置信度 = `sum(实际提交因子的权重) + 入口加成`。当置信度低于 `ChallengeThreshold = 0.50` 时，未来将触发补充验证（§8.1）。当前实现返回 `need_challenge=true` 但**不阻塞**——因子缺失永不阻塞是一个显式设计选择。

### 3.5 主密钥管理

GyID 主密钥（`gyid_master.key`）是单一信任根：

```
路径：/opt/geoyuan-ssh/data/gyid_master.key
大小：32 字节（256 位）原始二进制
权限：0600，所有者 geoyuan:geoyuan
轮换：计划 90 天双密钥过渡（§8.6）
共享：SSH 守护进程与 API 进程（通过 GEOYUAN_DATA_DIR 环境变量指向同一文件）
用途：HMAC-SHA256（GyID 推导）+ HS256（会话 JWT 签名）
```

SSH 守护进程和 API 进程**必须读取同一物理文件**。这一不变量保证了跨入口时，相同用户名 + 相同规范化因子 → 相同 HMAC → 相同 GyID。

若密钥泄露，理论上攻击者可离线生成任意人的 GyID。但：
- 远程窃取不可行——密钥永不传输，仅存在服务器本地磁盘。
- 本地窃取需以 `geoyuan` 用户身份访问文件系统，这已等价于完整系统接管。
- 密钥轮换可缓解：轮换后，所有此前推导的 GyID 不再对新密钥稳定——实质上使旧绑定失效（§8.6 讨论了优雅过渡机制）。

### 3.6 防重放挑战-响应

两阶段 API 协议防止登录请求重放：

```
POST /api/v1/auth/gyid-init
  输入：{ username }
  输出：{ session_id, challenge（16 字节随机数的 base64 编码）, expires_in: 120 }

POST /api/v1/auth/gyid-complete
  输入：{ session_id, challenge, username, factors, entry_type }
  输出：{ gyid, confidence, session_token (JWT), new_binding }
```

Challenge 为**一次性消费**——成功后立即从服务端 map 删除。对相同 `session_id + challenge` 第二次调用 `gyid-complete` 返回 HTTP 401。TTL 120 秒限定了重放窗口。

---

## 4 三入口架构

### 4.1 核心承诺

GyID 的核心承诺：**三入口共享同一用户名锚点 + 同一 HMAC 密钥 = 同一身份**。

```
 ┌─────────────┐   ┌─────────────┐   ┌─────────────┐
 │  SSH 入口   │   │  Web 入口   │   │ 移动端入口   │
 │    :22      │   │ Nginx /api  │   │  iOS/Android│
 └──────┬──────┘   └──────┬──────┘   └──────┬──────┘
        │                 │                 │
        │  （所有进程读取 gyid_master.key）  │
        └─────────┬───────┴───────┬─────────┘
                  │               │
            geoyuan-ssh      geoyuan-api
                  │               │
                  └───────┬───────┘
                          │
                   SQLite WAL 模式
                          │
               ┌──────────┴──────────┐
               │ gyid_registry       │ gyid_binding
               │  用户名锚点          │  每用户 GyID 历史
               └─────────────────────┘
```

### 4.2 SSH 入口

从 SSH 协议层和 TCP 连接采集因子：

| 因子 | 来源 |
|---|---|
| `src_ip` | `net.Conn.RemoteAddr()` |
| `ssh_pubkey_fp` | `ssh.PublicKey.Fingerprint()`（SHA-256） |
| `hostname` | 反向 DNS 查询（可选，永不阻塞） |

首次从 Web/Mobile 登录（无 SSH 公钥）时，服务端自动创建一个 pending 占位用户条目。SSH 因子是协议层密码学信号，使这一入口具有最高置信度（纯 SSH 最大置信度 0.55，完整版 Web 浏览器为 0.75）。

### 4.3 Web 入口

三个 HTTP 端点，均在 `/api/v1/auth/` 下：

| 端点 | 输入 | 输出 |
|---|---|---|
| `POST gyid-init` | `{ username }` | `{ session_id, challenge, expires_in }` |
| `POST gyid-complete` | `{ session_id, challenge, username, factors, entry_type }` | `{ gyid, confidence, session_token, new_binding }` |
| `GET me` | Bearer JWT | `{ username, gyid, bindings: [...] }` |

浏览器客户端（`gyid-client.js`，原生 JS，11.7 KB，零依赖）采集：

| 因子 | 实现 |
|---|---|
| `device_uuid` | `localStorage`，首次访问时生成 |
| `browser_fp` | SHA-256(Canvas + WebGL + 屏幕尺寸 + UserAgent + 时区) |
| `gps` | `navigator.geolocation`（需用户授权） |
| `src_ip` | 服务端从 `X-Forwarded-For` 读取（Nginx 代理） |
| `hostname` | `window.location.hostname` |

### 4.4 Mobile SDK

iOS（Swift，Swift Package Manager）：

```
DCAppAttestGenerator  → DeviceCheck（硬件认证）
CLLocationManager     → GPS 坐标
PHPhotoLibrary        → 相册 EXIF GPS（需用户授权）
IDFV                  → 供应商作用域设备标识符
```

Android（Kotlin，minSdk 26）：

```
PlayIntegrity API           → Google Play 完整性认证
FusedLocationProviderClient → GPS
MediaStore EXIF             → 相册 GPS
BSSID                       → 当前接入点 MAC 地址
ANDROID_ID                  → 设备唯一 ID
```

Mobile SDK 执行与 Web 入口**完全相同**的 `gyid-init → gyid-complete` 协议。仅 `entry_type` 字段不同（`"mobile"` / `"ios"` / `"android"`）。服务端跨入口统一处理——仅置信度权重表有差异。

---

## 5 STRIDE 安全分析

本节基于 **STRIDE** 威胁模型（Spoofing 冒充、Tampering 篡改、Repudiation 否认、Information Disclosure 信息泄露、Denial of Service 拒绝服务、Elevation of Privilege 权限提升）对 GyID 进行逐项分析。

### 5.1 冒充（Spoofing）

| 攻击 | 分析 | 缓解 |
|---|---|---|
| **用户名冒充** | 攻击者仅知受害者用户名，即可提交任意因子集并收到新的 binding。这是因子集容差设计的代价——因子不缺失不阻塞，攻击者看似合理的因子集同样不阻塞。 | （1）**挑战阈值**：置信度 < 0.50 即将触发补充验证（邮件 OTP、已有会话确认）。（2）**首次入口授权**：计划中——新入口需从已认证入口确认后方可视为可信。（3）**因子独立验证**：未来——交叉检查客户端自报 GPS/IP 与服务端可观测信号。 |
| **SSH 密钥冒充** | 攻击者窃取受害者 SSH 私钥。 | SSH 公钥认证与 GyID 正交——GyID 绑定到协商得到的公钥指纹。私钥窃取仍是标准密钥管理问题，非 GyID 特定漏洞。被盗密钥产出的 GyID 精确匹配某一条 binding；撤销需密钥轮换或 GyID 主密钥轮换。 |
| **浏览器指纹克隆** | 攻击者复现受害者的 Canvas + WebGL + UA + 时区合成指纹。 | 浏览器指纹可被克隆是业界已知事实。GyID 通过两点缓解：（a）不将其定为最高权重（0.10 / 1.00）；（b）需要额外因子（GPS、IP）才能形成可信 binding。完美克隆的浏览器指纹本身无法构造 GyID——必须与主密钥结合。 |

### 5.2 篡改（Tampering）

| 攻击 | 分析 | 缓解 |
|---|---|---|
| **HMAC 输出伪造** | 无主密钥情况下，从任意用户名 + 因子计算正确 GyID。 | **不可行**。HMAC-SHA256 + 256 位密钥对 MAC 伪造提供 128 位安全强度。密钥永不传输，仅在服务器本地磁盘。 |
| **因子注入升级置信度** | 在已有 binding 中插入额外因子以提升置信度。 | HMAC 对排序后的因子集确定性。添加或删除任何因子都会改变 canonical string，产出**不同** GyID——而非同一身份的置信度升级。 |
| **JWT 篡改** | 修改会话令牌以冒充用户或提升权限范围。 | HS256 签名，使用同一 256 位主密钥。拒绝 `alg:none`，每次请求验证签名。JWT 有效期 1 小时；无黑名单（§8.2）。 |

### 5.3 否认（Repudiation）

| 攻击 | 分析 | 缓解 |
|---|---|---|
| **攻击者否认提交过某 GyID** | 因 GyID 是公开因子 + 服务端秘密密钥的确定性函数，用户可以否认任何 binding——"这个 GyID 可能是任何观察过我因子的人生成的"。 | **服务端 HMAC 绑定是不可否认的**。只有服务器知道主密钥。Binding 表中出现 GyID 证明服务器在某时刻接受了该用户名 + 因子集。但这**不证明用户有意提交了该因子集**——因子集容差设计为强制/胁迫场景留下开放空间。 |
| **Challenge 重放不可否认** | Challenge 一次性消费；服务端记录已消耗 session_id。 | 服务端维护的 `gyid_binding` 表含时间戳，为取证分析提供审计轨迹。 |

### 5.4 信息泄露（Information Disclosure）

| 攻击 | 分析 | 缓解 |
|---|---|---|
| **主密钥泄露** | 攻击者读取 `/opt/geoyuan-ssh/data/gyid_master.key`。 | **最危险攻击面**。缓解：（a）`chmod 0600`，所有者 `geoyuan:geoyuan`；（b）密钥永不传输；（c）计划集成 HSM / KMS；（d）Shamir 秘密共享密钥分裂跨 3 台服务器（§8.6）。 |
| **用户名枚举** | 攻击者对常见用户名发起 gyid-init，观察新用户与已有用户的差异。 | **按设计，无差异**。新老用户收到相同的 `session_id + challenge` 响应。Binding 在服务端创建，API 响应不暴露存在性。 |
| **JWT 泄露导致因子暴露** | 会话令牌含用户名；若泄露，攻击者可继续访问 `/me`。 | 1 小时有效期；bearer 令牌作用域限制为登录用户自身 binding。无服务端黑名单（计划 §8.2）。 |

### 5.5 拒绝服务（Denial of Service）

| 攻击 | 分析 | 缓解 |
|---|---|---|
| **主密钥轮换导致大规模失效** | 密钥轮换后，所有此前推导的 GyID 不再对新密钥稳定——实质上使每条 binding 失效。 | 计划中的双密钥过渡：宽限期（如 30 天）内，服务器同时接受旧密钥和新密钥计算的 HMAC，之后永久退役旧密钥。 |
| **Challenge 洪水** | 攻击者提交海量不同 `username` 耗尽 session/challenge map。 | 当前**未限流**——已知缺口。计划：per-IP + per-username 对 `gyid-init` 限流。 |
| **SQLite 写入竞争** | 同一用户名的并发 `gyid-complete` 可能引发 WAL 竞争。 | 生产数据（§7.2，Phase H）显示在真实负载下零 SQLite 锁事件。SQLite WAL 模式对单进程 workload 的并发读 + 串行写处理高效。 |

### 5.6 权限提升（Elevation of Privilege）

| 攻击 | 分析 | 缓解 |
|---|---|---|
| **通过因子添加升级置信度** | 攻击者从合法获取的低置信度 binding 出发提升它。 | 不可能。HMAC 是确定性的。添加因子产出**新** GyID（不同 canonical string），而非对旧 GyID 的置信度升级。置信度与每条唯一 binding 关联，不在 binding 内部升级。 |
| **跨 binding 身份混淆** | SSH 入口创建 binding；Web 入口另行创建；攻击者声称它们是同一人。 | 每条 binding 记录各自的 GyID + 因子集 + 时间戳。跨 binding 关联需服务端逻辑（如"相同 device_uuid 跨入口 → 可能跨 binding"）。此类关联仅具信息价值，不授权访问另一 binding 的权限。 |

### 5.7 钓鱼抗性（已知缺口）

与 FIDO2/WebAuthn 不同，GyID **无域绑定**。钓鱼网站可托管仿冒的 `gyid-init`/`gyid-complete` 端点，收集客户端自报因子后转发给合法 API。GyID 的因子（GPS、browser_fp、device_uuid）对钓鱼者**大多无用**——无法被重放提取敏感数据——但域绑定的缺失仍是一个已识别的弱点。§8.5 讨论了缓解方案。

---

## 6 与认证标准的对比

### 6.1 结构化特性矩阵

| 维度 | GyID v2 | FIDO2/Passkeys | OAuth 2.0 + JWT | 生物识别（ISO 19794） |
|---|---|---|---|---|
| **依赖秘密字符串** | ❌ | ❌（硬件或生物解锁） | ✅（客户端密钥） | ❌ |
| **依赖硬件** | ❌ | ✅（硬件密钥或硬件绑定平台） | ❌ | ✅（生物传感器） |
| **首次登录摩擦** | 直接可用，无需预先注册 | 需带外配对 | 需密钥分发 | 需注册 + 模板存储 |
| **匿名/临时身份** | ✅（新用户名自动注册） | ❌（显式 RP 注册） | ✅（配合 PKCE） | ❌（生物注册必需） |
| **设备丢失影响** | localStorage 清除即清除 | 同步风险或结构化恢复 | 密钥泄露即轮换 | 生物信号不可撤销 |
| **AI 密码破解抗性** | ✅ 无密码可猜 | ✅ 无密码可猜 | ⚠️ 密钥是离线目标 | ✅ 无密码可猜 |
| **SSH/CLI 覆盖** | ✅ 原生 :22 集成 | ⚠️ 需 YubiKey | ✅（委托认证） | ❌ |
| **因子缺失不阻塞** | ✅ 核心设计 | N/A（单一认证器，二元结果） | N/A | ❌（传感器失败 = 失败） |
| **连续置信度打分** | ✅（加权求和） | N/A（认证器成功/失败） | N/A | ❌ |
| **钓鱼抗性** | ⚠️ 无域绑定 | ✅ 域作用域凭证 | ⚠️ 依赖具体流程 | ✅ 模板绑定 |
| **隐私（跨 RP 跟踪）** | ✅ 无共享标识符 | ⚠️ 硬件密钥可能持久 | ✅ 无持久标识符 | ⚠️ 生物识别重识别风险 |
| **标准化程度** | 研究原型 | W3C / FIDO Alliance | RFC 6749 / RFC 7519 | ISO/IEC 19794 |
| **部署复杂度** | 低（HMAC + SQLite） | 高（硬件 + 协议栈） | 中 | 高（传感器 + 模板存储） |
| **离线能力** | 服务端密钥推导（无法离线验证） | 认证器本地验证用户 | 令牌 bearer 模型 | 传感器本地匹配 |

### 6.2 设计空间定位

GyID 不是 FIDO2/Passkeys 或 OAuth 2.0 的**替代**，而是互补的定位：

| 适合 GyID 的场景 | 适合 FIDO2/Passkeys 的场景 | 适合 OAuth 2.0 的场景 |
|---|---|---|
| 日常低摩擦多入口登录 | 高价值金融交易，要求抗钓鱼 | 第三方委托（用 X 登录） |
| 无预先注册的匿名用户到达 | 有硬件能力的已知用户 | API 访问委托 |
| 临时/短生命周期身份场景 | 可接受硬件认证器的任何场景 | 服务器到服务器 / 机器到机器认证 |

成熟部署可组合三者：GyID 作为快速日常通道，FIDO2 作为敏感操作第二因子，OAuth 处理第三方集成。

---

## 7 生产实现与评估

### 7.1 部署

| 层 | 位置 | 运行时 |
|---|---|---|
| HMAC 核心 | `ssh/internal/gyid/gyid.go` | 共享库，Go，SSH 守护进程与 API 共用 |
| 因子存储 | `ssh/internal/store/store_gyid.go` | SQLite WAL 模式，单进程 |
| API 服务器 | `ssh/cmd/api/main.go` | Go `:3002`，systemd 单元 `geoyuan-api` |
| SSH 守护进程 | `ssh/main.go` | Go `:22`，systemd 单元 `geoyuan-ssh` |
| 浏览器客户端 | `public/gyid-client.js` | 原生 JS，11.7 KB，零依赖 |
| iOS SDK | `gyid-mobile/ios/` | Swift，Swift Package Manager |
| Android SDK | `gyid-mobile/android/` | Kotlin，minSdk 26，Gradle |

生产环境：阿里云新加坡（ecs.g7，2 vCPU / 8 GB），Nginx 反向代理，`GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data` 被两个 systemd 服务共享。

### 7.2 测试套件与结果

完整测试计划见 `docs/gyid-test-plan.md`（§8 含执行结果），可视化总结见 `gyid-test-summary/gyid-test-summary.html`。

| Phase | 覆盖 | 结果 |
|---|---|---|
| A · 基线 | `go test -race` / `go build` / `npm build` | 全 PASS |
| B · 密码学核心 | 确定性、规范化、置信度分级、**跨入口同 GyID 保证** | 全 PASS（一个 P0 bug 发现并修复为 v2——entry 类型错误进入 HMAC 输入，导致跨通道身份碎片化） |
| C · API 契约 | 32 个测试用例：init/complete/me + 边界条件 + entry 路由 | 32 PASS / 0 FAIL |
| D · 安全 | JWT 篡改、Challenge 重放、洪水测试、文件系统权限、日志泄露 | 4 PASS / 2 WARN（用户名冒充暴露 + 用户名白名单缺口——均为设计暴露，非实现意外） |
| E · 跨入口 | 真实 SSH 密钥登录 + Web curl 模拟 + 相同因子 → 相同 GyID | 11 PASS / 2 脚本误报（人工复验 PASS） |
| F · 浏览器 | `gyid-client.js` + API_BASE 静态验证 | 17 PASS；交互式 E2E 被浏览器自动化环境阻塞——已被 Phase C/E 协议层测试覆盖 |
| H · 性能 | 服务器本地 benchmark | `gyid-init`：8,206 QPS，p95 23 ms；`gyid-complete`：真实负载下零 SQLite 锁竞争 |

### 7.3 活样本：一个用户的三条 binding

生产数据库摘录（用户 `samhuang`，user_id = 28）：

```sql
sqlite> SELECT entry_type, substr(gyid,1,12), confidence, factor_count, last_seen
       FROM gyid_binding WHERE username='samhuang' ORDER BY last_seen;

entry   gyid(前12)   conf  factors  last_seen
────    ──────────   ────  ──────  ──────────────────────
ssh     8f2c63f87eb7 0.50      2  2026-12-08T01:11:57Z   ← SSH 真密钥登录
web     2e388f476ff0 0.70      6  2026-12-08T01:11:47Z   ← curl 模拟浏览器
web     341c2ee6c02b 0.40      4  2026-12-08T01:59:50Z   ← 真实浏览器（browser_use）
```

三条 binding、三个不同 GyID、同一用户名、同一 user_id。第三条（真实浏览器，4 因子，置信度 0.40）低于 `ChallengeThreshold`——但登录**成功了**。browser_use 虚拟环境未完全启用 GPS，因子从 6 → 4，置信度从 0.70 → 0.40——但认证永不阻塞。这正是因子集容差设计承诺在生产服务器上的实证。

---

## 8 局限与路线图

### 8.1 挑战式认证

当前当 `confidence < ChallengeThreshold` 时，响应包含 `need_challenge=true`——但**未触发实际的补充验证**。计划的挑战机制：

- **邮件 OTP**：首次见到某用户名的新 binding 时，向用户注册邮箱发送 6 位 OTP。
- **已有会话确认**：向同一用户名已认证设备推送"是你吗？"对话框。
- **第二 DeviceCheck 因子**：让发起设备再次执行 `DCAppAttestGenerator` 并将生成的证明作为补充证据。

这关闭了 §5.1 中识别的用户名冒充缺口。

### 8.2 JWT 黑名单

引入 Redis 存放 JWT ID（`jti`）+ 24 小时 TTL。设备丢失 → 立即撤销令牌，而非等待 1 小时过期。

### 8.3 真机移动测试

将 `gyid-mobile/` 迁移至 Xcode / Android Studio，在真机上验证 `DeviceCheck`、`PlayIntegrity` 和 `EXIF GPS` 的实际值，并刻画跨异构设备的置信度分布。

### 8.4 服务端独立因子观测

客户端自报 GPS 可通过以下服务端可观测信号交叉验证：

| 客户端声称 | 服务端交叉检查 |
|---|---|
| `gps = -37.8123, 144.9678`（墨尔本） | IP 地理定位（Cloudflare Radar / MaxMind GeoIP2）→ 墨尔本附近 → 置信度提升 |
| `bssid = AA:BB:CC:DD:EE:FF` | 公开 WiGLE 社区 BSSID 数据库 → 位置一致性 |
| `src_ip = 10.0.0.1` | Nginx `X-Forwarded-For` → 确认同 IP → 置信度提升 |

服务端可观测信号独立于客户端自报值，提供带外完整性检查。

### 8.5 钓鱼抗性增强

GyID 当前无域绑定（§5.7）。缓解选项：

1. **Origin 因子作为 binding 元数据**（非哈希输入）。记录 `Origin` 头（浏览器）或 hostname（SSH）到 binding。服务端可标记"从非预期域登录"为风险指标。
2. **FIDO2 凭证作为可选因子**。若配置，则将凭证断言作为高权重（0.25）因子，隐式继承 FIDO2 的域绑定。未配置时退化至 GyID 原生路径。

### 8.6 去中心化主密钥

当前密钥模型：单文件在单台服务器磁盘（0600）。未来：用 Shamir 秘密共享将密钥分成 `k=2 of n=3` 分片，分布在三台地理独立服务器。启动时需任意两片重建 HMAC 密钥。单台服务器被盗无法恢复完整密钥。

---

## 参考文献

[1] M. Gasser, "A Randomized Replacement Strategy for Password Protection," *Communications of the ACM*, vol. 22, no. 11, pp. 612–613, 1979.

[2] Zou et al., "Password Guessing Using Large Language Models," in *Proceedings of USENIX Security Symposium*, 2025.

[3] FEPGuesser: Feedback-Information Enhanced Password Guesser, in *IEEE Transactions on Information Forensics and Security*, 2025.

[4] ISACA, *Future-Proof Access: Overcoming Authentication Weaknesses With AI-Resistant Design*, 2026.

[5] Verizon Business, *2024 Data Breach Investigations Report*, 2024.

[6] NIST SP 800-63B-4, *Digital Identity Guidelines: Authentication*, U.S. National Institute of Standards and Technology, July 2025.

[7] FIDO Alliance, "Displace Password + OTP Authentication with Passkeys," white paper, 2024.

[8] ISO/IEC 9798-1:2010, *Information technology — Security techniques — Entity authentication — Part 1: General*.

[9] ConSec, "Privacy-Enhancing Context Authentication from Location-Sensitive Data," *Sensors*, vol. 21, no. 4, 2021.

[10] PrivLocAuth, "Enabling Location-Aware Cross-Domain UAV Authentication with Zero-Knowledge Proofs," *Electronics*, vol. 14, no. 5, 2025.

[11] RIS-CLA, "Reviving Channel-State-Information-Based Continuous Location Authentication," in *Proceedings of IEEE S&P*, 2026.

---

## 附录 A · 规范化规范

| 因子 | 规范化规则 | 实现要点 |
|---|---|---|
| IPv4 地址 | 各字节去除前导零；IPv6 保持原样 | 手动字符串操作；避免 `net.ParseIP()` 对带前导零但等价 IPv4 返回 nil |
| GPS 经纬度 | 字符串截断（floor）至 4 位小数；**不使用 `%04f` 四舍五入** | 对小数部分直接 `[:4]` 截断；在第 4 位小数处四舍五入会在 ±50 厘米边界引发哈希跳变 |
| SSH 公钥指纹 | 小写；冒号分隔 | 匹配 OpenSSH 协议输出 `sha256:aA:BB:cc:...` |
| 浏览器指纹 | SHA-256 十六进制；小写 | 合成：Canvas + WebGL + 屏幕 + UA + 时区，拼接后哈希 |
| `X-Forwarded-For` 链 | 取链中第一个 IP（发起客户端）；去除尾部代理条目 | Nginx 配置 `$http_x_forwarded_for = $remote_addr`（单跳） |

**为何截断而不是四舍五入？** 在第 4 位小数处四舍五入会在 ±50 厘米边界产生歧义——物理上相同的两次 GPS 读数可能四舍五入为不同值。向下截断是确定性的，提供 11 米精度，足以满足人类位置识别。

---

## 附录 B · 许可证声明

本白皮书及其关联的所有材料（设计文档、测试计划、参考实现、接入指南、API 规范、部署脚本）受**双层许可证**约束——完整条款见同目录 [LICENSE](./LICENSE)。

- **非商业用途**：Creative Commons Attribution-NonCommercial-NoDerivatives 4.0 International Public License。免费，要求署名，禁止商业使用和衍生作品。
- **商业用途**：**必须支付许可费用并与作者签署书面协议**，无论规模大小。商业用途包括：将本技术纳入付费产品、为付费客户提供集成服务、用作商业决策依据、或创建商业竞争产品。商业许可不授予免费再授权权利——衍生作品在被第三方商业使用时仍需付费。

申请方式：通过项目仓库的 Issue 或 PR 联系作者。

若本附录与 LICENSE 文件冲突，以 LICENSE 文件为准。

**版权声明 © 2026 Sam Huang, Geoyuan Project. 保留所有权利。**

---

*GyID v2 · Geoyuan Identity · https://github.com/huanghe2026/diliy.cn*
