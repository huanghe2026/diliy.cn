---
title: "GyID 白皮书 · 新一代动态身份识别"
layout: default
---

# GyID — 新一代动态身份识别

**白皮书 v1.0 · 2026-12-08**

> *摘要：人工智能时代，密码正在成为一种可被破解的脆弱基础设施。
> 本文提出 GyID（Geoyuan Identity）——一种不依赖密码的动态身份识别方案。
> GyID 不证明你"知道什么"，而证明你"现在是怎样的一个人"。
> 它把用户名、设备指纹、网络位置、地理位置、相册元数据等多种上下文因子
> 交给服务端的 HMAC-SHA256 主密钥，每次登录生成一个全新的、不可预测的、
> 但对同一设备同一位置稳定的 32 位十六进制身份哈希。
> 当这些因子中的任何一项被替换或缺失，登录都不阻塞——身份只在置信度上降级，
> 永远不消失。本文档记录了这个想法的理论来源、设计细节、安全分析、
> 以及一份已经在生产环境中跑通的开源实现的完整证据链。*

---

## 目录

1. [第一章：密码的终结 — AI 时代的认证危机](#第一章密码的终结--ai-时代的认证危机)
2. [第二章：从"知道"到"是" — 回归人类身份识别的本质](#第二章从知道到是--回归人类身份识别的本质)
3. [第三章：GyID 动态身份哈希设计](#第三章gyid-动态身份哈希设计)
4. [第四章：三入口架构](#第四章三入口架构)
5. [第五章：安全分析与威胁模型](#第五章安全分析与威胁模型)
6. [第六章：与现有方案的对比](#第六章与现有方案的对比)
7. [第七章：生产实现证据](#第七章生产实现证据)
8. [第八章：路线图与开放问题](#第八章路线图与开放问题)
9. [参考资料](#参考资料)
10. [附录：开源协议声明](#附录开源协议声明)

---

## 第一章：密码的终结 — AI 时代的认证危机

### 1.1 密码的三千年

密码学上的"口令"（watchword / parole）最早可追溯到罗马军团的夜间哨兵制度：
只有知道那个每天更换的秘密词的人才能进入军营。[1] 两千年来，口令的基本逻辑没有变——
**认证 = 证明你知道某个不应该被别人知道的字符串**。

这个逻辑在 20 世纪被数字化后成就了互联网的身份基础设施。但它从第一天起就在对抗
一个结构性问题：人类不擅长记住秘密字符串，也不擅长管理它们的保密性。
密码越长越复杂越安全，但越难记；越短越简单越好记，但越容易被破解。

### 1.2 AI 正在加速密码的死亡

传统密码破解（字典攻击、彩虹表、Hashcat + GPU）已经是行业常识。
但 2024–2025 年发表的两篇论文把这个威胁推进到了一个新的量级：

- **USENIX Security 2025 的 PASSLLM** [2]：用 Low-Rank Adaptation 微调的大语言模型，
  在拿到用户的个人资料信息（email、名字、生日）后，针对单个用户生成 1,000 个猜测，
  命中显著高于传统规则方法。作者用模型蒸馏把速度再提升了 11.5 倍。

- **IEEE 2025 的 FEPGuesser** [3]：把自然语言预训练模型 + Variational AutoEncoder
  结合，首次展示了参数高效微调可以同时捕捉密码的语义和统计结构。

- **ISM 2026 行业报告** [4] 进一步指出：PassGAN 等深度学习工具已经被训练在
  数十亿条泄露凭证上，它不再依赖语言模型的"生成能力"，而是直接学习人类
  密码的分布模式——**攻击者不需要比你更聪明，只需要见过足够多的你这种人**。

Verizon 2024 数据泄露调查报告 [5] 显示：**80% 的泄露事件可以追溯到弱密码或被盗凭证**。
AI 把这个比例推得更高，同时把攻击成本压得更低。

### 1.3 NIST 800-63B-4 的新立场

2025 年 7 月发布的 NIST SP 800-63B-4（数字身份指南 · 认证部分）[6] 有几个意义深远的转向：

1. **不再推荐强制字符复杂度**。NIST 明确说：不要强制混合大小写、数字、符号，
   不要强制定期更换密码（除非有泄露证据）。
2. **单因子密码最小长度从 8 提升到 15**。
3. **强制要求 phishing-resistant 认证**（即 FIDO2/Passkeys）作为 AAL2 以上
   的必需方案，SMS OTP 不再满足 AAL2。

这是密码时代的正式讣告。政府标准已经不再相信密码能单独承担认证任务。
问题是——**Passkeys/FIDO2 并不是对所有人、所有场景都适用的**。

### 1.4 现有无密码方案的盲区

FIDO2/Passkeys [7] 是目前最成熟的无密码方案，但它有几个结构性的盲区：

| 场景 | Passkeys 的表现 |
|---|---|
| 新设备首次登录 | 需要额外入口（邮件/短信/二维码配对） |
| SSH / 命令行 | 标准 WebAuthn 无法原生覆盖，需要 YubiKey 等硬件 |
| 匿名/临时身份 | Passkeys 需要显式注册，不支持"没有预注册的人来了也能登录" |
| 设备丢失 | 多设备同步 passkeys 有隐私风险；硬件 key 丢了需要恢复流程 |
| 低互信场景 | 你得相信每个 Relying Party 正确实现了 domain binding |

这些盲区并不是 FIDO2 的 bug——它的设计目标是为 Web 上的金融级交易提供
抗钓鱼强认证。当我们要解决的问题是"任何设备、任何入口、任何时候都能识别出
同一个人"时，我们需要一个**不同的身份范式**。

---

## 第二章：从"知道"到"是" — 回归人类身份识别的本质

### 2.1 人类如何识别一个人

当你在机场接一个老朋友，你做的事情不是让他报一个只有你们俩知道的暗语。
你会同时处理：

- **视觉**：他的脸、走路姿势、穿着
- **声音**：他说的第一句话的音色
- **时间/地点**：他约好了在这个出口出现
- **历史上下文**：这个人过去 10 年每次旅行都从这个出口走
- **行为模式**：他拿行李的手、打电话的方式

没有任何一项是"秘密"。但把这些非秘密的、独立可观察的、可能有时会
缺失的信号放在一起，你几乎不会认错人。这就是人类识别的核心：
**综合多模态上下文，而不是验证单一秘密**。

### 2.2 传统认证的三要素

NIST 和 ISO 把认证因子分成三类 [6][8]：

- **Something you know**（你知道的）：密码、PIN、安全问题 → **脆弱，可被窃取/推断**
- **Something you have**（你拥有的）：手机、硬件 key、证书 → **可以丢失/被盗**
- **Something you are**（你是）：生物识别、IP 地址、设备特征 → **难伪造，但单一信号不够**

三要素的问题不在于任何一项不好，而在于它们被设计成了**必须有、必须秘密、
必须正确**的刚性门槛。当其中任何一项出错（密码忘了、手机丢了、生物特征
因受伤改变），整个认证就失败了。

### 2.3 GyID 的范式转移：Something you *are now*

GyID 提出第四类身份信号——**动态上下文身份**：

> 身份不是一个静态的秘密字符串，而是一个动态的、由多个独立的、可能会缺失的
> 上下文因子共同构成的哈希值。当因子集稳定时，身份稳定；当因子缺失时，
> 身份**不消失，只在置信度上降级**。

用公式表达这个范式：

```
传统：  Auth = f(secret)                   →  必须正确
GyID：  Auth = f(key, username, [factors])  →  因子可缺，整体可降级
```

这带来一个关键设计决策（[commit 24e98dc](https://github.com/huanghe2026/diliy.cn/commit/24e98dc)）：
**entry 类型（SSH / Web / Mobile）不进入哈希**。原因是——
"我"在不同入口下是同一个人。如果 entry 进哈希，同一人在不同入口就会得到
不同的 GyID，这就违背了"设备+因子定义身份，入口只做记录"的原则。

### 2.4 因子的哲学

GyID 的因子可以分成四类：

| 类 | 因子 | 来源 | 稳定性 |
|---|---|---|---|
| **锚点** | username | 用户自行输入 | 极高（用户自主掌握） |
| **设备** | ssh_pubkey_fp, browser_fp, device_uuid, DeviceCheck, ANDROID_ID | 设备 / 协议层 | 高 |
| **网络** | src_ip, bssid | TCP / 路由器 | 中（IP 会变） |
| **环境** | gps, photo_exif_gps, hostname | 位置 / 相册 | 中-低（会变、可能缺失） |

关键设计：**服务端无法独立验证客户端自报的因子**。浏览器说"我的 GPS 在
-37.8123, 144.9678"，服务端不知道它是不是真的在那里——除非你接了额外的
信号源（Cloudflare Radar、基站三角测量、WiFi 指纹）。GyID 目前的版本
选择**信任客户端自报 + 因子规范化**（GPS 截断到 4 位小数消除抖动，
IP 去前导零消除表示法差异）。这是一个有意的设计权衡——我们在讨论路线图时
会回到这个点。

---

## 第三章：GyID 动态身份哈希设计

### 3.1 核心公式

GyID v2（2026-12-08 起生效）：

```
canonical_string = "GYID:v2|u=<username>|f=<sorted_factors>"
GyID = HMAC-SHA256(master_key, canonical_string)[:16].hex()
     = 32 个十六进制字符
```

**没有 `|e=<entry>`**——entry 不参与哈希，只用于服务端记录和 confidence 加权。

### 3.2 因子规范化（Canonicalization）

规范化是 GyID 设计里最容易被忽略但最关键的部分。
如果没有规范化，"192.168.001.010" 和 "192.168.1.10" 会得到不同的哈希，
"-37.812399" 和 "-37.812340"（同样位置，第 5 位小数抖动）也会。
规范函数 [canonicalizeFactors()](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/gyid/gyid.go) 做了三件事：

| 因子 | 规范化方法 | 原因 |
|---|---|---|
| **IP** | 手动去前导零 | `net.ParseIP()` 对带前导零的 IPv4 可能返回 nil |
| **GPS** | 字符串截断到 4 位小数 | 不用 `%04f` 四舍五入，否则微小抖动会改变哈希 |
| **SSH FP** | 统一小写 + 带冒号 | 协议层就长这样 |

GPS 截断到 4 位小数 ≈ 11 米精度——对人类位置识别足够，同时消除了
GPS 信号的自然抖动（通常在 5-15 米范围）。

### 3.3 Confidence 加权

每个因子对身份唯一性的贡献不一样。表 [Weights](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/gyid/gyid.go) 定义了：

| 因子 | 权重 | 含义 |
|---|---|---|
| ssh_pubkey_fp | 0.25 | 协议层强身份，私钥只有你有 |
| device_check (iOS) | 0.25 | Apple 硬件级设备认证 |
| webauthn_cred | 0.25 | FIDO2 credential |
| device_id (Android) | 0.15 | ANDROID_ID / IDFV |
| src_ip | 0.20 | TCP 层弱身份（NAT 下不唯一） |
| browser_fp | 0.10 | Canvas+WebGL+UA+TZ 合成指纹 |
| gps | 0.10 | 地理位置 |
| photo_exif_gps | 0.05 | 相册 EXIF 元数据 |
| entry bonus | +0.05 | 三端自证因子多 |

最终 confidence = sum(权重 of 实际提交的因子) + entry bonus。
这就是"因子缺失不阻塞登录"的机制——confidence 降到某个阈值以下
（ChallengeThreshold = 0.50）时，**未来会触发额外挑战，但现在不阻塞**。

### 3.4 主密钥（Master Key）

```
/opt/geoyuan-ssh/data/gyid_master.key
  ├─ SSH 进程启动自动生成（首次）
  ├─ API 进程 GEOYUAN_DATA_DIR 环境变量 → 读同一个文件
  ├─ 权限 0600，32 bytes raw binary
  ├─ 轮换: 90 天双 key 过渡
  └─ 用途: HMAC-SHA256(GyID) + HS256(JWT)
```

SSH 进程和 API 进程读**同一个物理文件**——这保证了在多入口下，
同一 username + 同一因子 → 同一 HMAC → 同一 GyID。
如果 key 泄露，理论上可以离线生成任意人的 GyID——但这需要拿到 key 文件本身，
这不是任何一个远程攻击者能做到的（key 只在服务器本地磁盘上，权限 0600）。

### 3.5 Challenge 防重放

为了防止 GyID 登录请求被重放，API 实现了一个两阶段协议：

```
POST /api/v1/auth/gyid-init        {username} → {session_id, challenge, expires_in:120}
POST /api/v1/auth/gyid-complete    {session_id, challenge, username, factors} → {gyid, token}
```

Challenge 是 16 字节随机数的 base64 编码，TTL 120 秒，**一次性消费**——
complete 被消费后立即从 map 删除，第二次 complete 同样的 session_id+challenge
会返回 401。

---

## 第四章：三入口架构

### 4.1 入口总览

GyID 的核心承诺是**三入口共享同一用户名锚点 + 同一 HMAC key = 同一身份**。

```
 ┌─────────────┐   ┌─────────────┐   ┌─────────────┐
 │  SSH 入口   │   │  Web 入口   │   │ Mobile 入口  │
 │  :22        │   │  Nginx /api │   │  iOS/Android │
 └──────┬──────┘   └──────┬──────┘   └──────┬──────┘
        │                 │                 │
        │   (进程间共享 gyid_master.key)    │
        └─────────┬───────┴───────┬─────────┘
                  │               │
            geoyuan-ssh      geoyuan-api
                  │               │
                  └──────┬────────┘
                         │
                  SQLite WAL (单进程)
                         │
               ┌─────────┴─────────┐
               │ gyid_registry     │ gyid_binding
               │  username 锚点    │  GyID 历史
               └───────────────────┘
```

### 4.2 SSH 入口

SSH 入口是最早被实现的入口（Phase 1，commit 8944989）。服务端从
TCP 连接和 SSH 协议层采集两个因子：

- `src_ip`：TCP 层直接拿的源 IP
- `ssh_pubkey_fp`：SSH 协商结束后从 `ssh.PublicKey` 取的指纹

hostname 尝试做反向 DNS（`lookup.PTR()`）但不阻塞——失败就缺失，
confidence 自动降级。

SSH 入口的 user_id 可以从 SSH pubkey 关联到本地 user。
新用户第一次用 Web/Mobile 登录时没有 pubkey，服务端会自动创建一个
pending 占位 user（commit 7567850 里发现并修复的 bug：user_id=0 导致
registry.CreateRegistry 失败）。

### 4.3 Web 入口（两阶段）

Web 入口（Phase 2，commit 7567850）暴露 3 个 API：

| 端点 | 方法 | 输入 | 输出 |
|---|---|---|---|
| `/api/v1/auth/gyid-init` | POST | `{username}` | `{session_id, challenge, expires_in}` |
| `/api/v1/auth/gyid-complete` | POST | `{session_id, challenge, username, factors}` | `{gyid, confidence, session_token, new_binding}` |
| `/api/v1/auth/me` | GET | Bearer JWT | `{username, gyid, bindings: [...]}` |

完整因子列表（由浏览器库 [gyid-client.js](https://github.com/huanghe2026/diliy.cn/blob/main/public/gyid-client.js) 采集）：

| 因子 | 来源 | 实现 |
|---|---|---|
| device_uuid | localStorage（首次生成随机 UUID） | 持久化 |
| browser_fp | Canvas + WebGL + Screen + UA + TZ | 合成指纹 |
| gps | `navigator.geolocation` | 需要用户授权 |
| src_ip | 从 `X-Forwarded-For` 读 | Nginx 代理后 |
| hostname | `window.location.hostname` | 直接可用 |

### 4.4 Mobile SDK

iOS（Swift，Phase 3，commit 01d1d15）：

```swift
// DeviceCheck / DCAppAttest — Apple 硬件级设备认证
// CLLocation — 地理位置
// PHPhotoLibrary / Media — 相册 EXIF GPS（需要用户授权）
// IDFV — 供应商 ID
```

Android（Kotlin）：

```kotlin
// PlayIntegrity API — Google Play 完整性认证
// FusedLocationProviderClient — GPS
// MediaStore EXIF — 相册 GPS
// BSSID — 当前路由器
// ANDROID_ID — 设备唯一 ID
```

Mobile SDK 把这些因子打包成 JSON，走和 Web 入口**完全相同**的
`gyid-init → gyid-complete` 协议，只是 `entry_type` 字段是 `"mobile"`
而不是 `"web"`。服务端不区分处理（除了 confidence 加权表）。

---

## 第五章：安全分析与威胁模型

### 5.1 威胁模型

| 攻击者 | 能力 | GyID 下的风险 |
|---|---|---|
| **普通用户 / 弱攻击者** | 知道目标的 username，能访问同一 API | 无法离线生成 GyID（需要 master key）；在线探测会被 challenge 防重放 + rate-limiting 拦住 |
| **中间人** | 能窃取 HTTP 请求、session_id、challenge | challenge 一次性消费，重放会被拒绝；session_token 是 HS256 JWT，没有 key 无法伪造 |
| **钓鱼网站** | 模仿 `diliy.cn` 诱导用户提交因子 | 与 FIDO2 不同，GyID 没有 domain binding——这是已知缺口；但 GyID 的因子（GPS、browser_fp）对钓鱼者无意义 |
| **有服务器访问权的内鬼** | 能读 `/opt/geoyuan-ssh/data/gyid_master.key` | **最危险的场景**——拿到 key 就能离线生成任意 GyID。缓解：key 文件权限 0600 + HSM 轮换 |
| **设备被盗** | 拿到登录过的手机 / SSH key | SSH key 仍然有效；Web localStorage device_uuid 可被清除；没有服务端绑定撤销机制 |
| **AI 密码破解** | PassLLM / PassGAN | **不适用**——GyID 没有"秘密字符串"，AI 没法猜一个不存在的东西 |

### 5.2 因子缺失不阻塞的设计风险

D-01 探测（[commit 7d19870](https://github.com/huanghe2026/diliy.cn/commit/7d19870)）暴露了一个有趣的风险：
**任何人只要知道别人的 username，就能为他创建新的 binding**。

我用 samhuang 的 username 提交了一个完整的 Web 因子集（但不是真的 samhuang 的因子），
API 把 samhuang 的 user_id（28）拿过来，创建了一条新的 web binding（confidence=0.40）。
这不是注入 bug——这是**设计承诺的代价**：

> "因子可以缺失，任何因子缺失不阻塞登录" → 反过来，
> "任何知道 username 的人都能提交一组看似合理的因子，不被阻塞"。

缓解策略：

1. **Challenge 挑战机制**（计划中）：confidence < 0.50 时触发额外验证（邮件 OTP / DeviceCheck 第二因子）
2. **新入口绑定需要主动授权**（计划中）：第一次从新 entry 见到时，要求用户在已认证入口确认
3. **服务端信号源**（未来）：接 Cloudflare Radar / 基站三角测量 / WiFi 指纹
   → 客户端自报因子 vs 服务端独立观测因子做 cross-check

### 5.3 JWT 安全

- **签名**：HS256，密钥即 master key（与 HMAC 共用）
- **有效期**：1 小时
- **篡改检测**：改签名或 `alg:none` 都会被 `jwt.Verify()` 拒绝
- **无黑名单**（计划中）：手机丢了后无法 revoke，除非等过期或改 key

---

## 第六章：与现有方案的对比

| 维度 | GyID v2 | FIDO2/Passkeys | OAuth 2.0 + JWT | 生物识别 |
|---|---|---|---|---|
| **依赖秘密字符串** | ❌ | ❌（硬件/生物解锁） | ✅（密钥） | ❌ |
| **依赖硬件** | ❌ | ✅（硬件 key 或硬件绑定） | ❌ | ✅（传感器） |
| **新设备首次登录** | 直接可用 | 需要额外配对流程 | 需要密钥 | 需要注册生物样本 |
| **匿名/临时身份** | ✅（新 username 自动创建） | ❌（需要显式注册） | ✅ | ❌ |
| **设备丢失** | localStorage 清了就清了 | 多设备同步有隐私风险 | 密钥泄露 | 生物样本不可撤销 |
| **AI 密码破解适用** | ❌ 无密码 | ❌ 无密码 | ⚠️ 密钥 | ❌ |
| **SSH/命令行覆盖** | ✅ 原生 | ⚠️ 需要 YubiKey | ✅ | ❌ |
| **因子缺失不阻塞** | ✅ 核心设计 | N/A | N/A | ❌（失败就是失败） |
| **confidence 概念** | ✅ | N/A | N/A | ❌ |
| **Phishing 抗性** | ⚠️ 无 domain binding | ✅ domain-scoped | ⚠️ | ✅ |
| **标准化程度** | 研究原型 | W3C / FIDO Alliance | RFC 6749 | ISO/IEC 19794 |
| **实现复杂度** | 低（HMAC + SQLite） | 高（硬件 + 协议栈） | 中 | 高 |

GyID 的核心优势在**多入口一致 + 因子缺失不阻塞 + 零硬件依赖**。
这些优势也是它的劣势——没有硬件绑定就没有硬件级安全保证，
没有 domain binding 就没有 FIDO2 的钓鱼抗性。

这不是替代关系，而是**互补关系**。一个成熟的体系可以同时有：

- GyID 作为日常登录的快速通道（confidence 足够时直接放行）
- FIDO2 作为高敏感操作的第二因子
- 生物识别作为移动端的 device attestation

---

## 第七章：生产实现证据

### 7.1 代码与部署

| 层 | 位置 | 服务 |
|---|---|---|
| HMAC 核心 | [gyid/internal/gyid/gyid.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/gyid/gyid.go) | 被 SSH + API 共享 |
| Store | [gyid/internal/store/store_gyid.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/store/store_gyid.go) | SQLite WAL |
| API | [gyid/cmd/api/main.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/cmd/api/main.go) | `:3002`, systemd `geoyuan-api` |
| SSH | [gyid/main.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/main.go) | `:22`, systemd `geoyuan-ssh` |
| 浏览器库 | [public/gyid-client.js](https://github.com/huanghe2026/diliy.cn/blob/main/public/gyid-client.js) | 纯原生 JS 11.7KB 零依赖 |
| Mobile iOS | [gyid-mobile/ios/](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/ios) | Swift SPM |
| Mobile Android | [gyid-mobile/android/](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/android) | Kotlin Gradle |

生产部署：阿里云新加坡，Nginx 反向代理，三个服务 systemd 管理。

### 7.2 测试计划与结果

完整测试计划见 [docs/gyid-test-plan.md](https://github.com/huanghe2026/diliy.cn/blob/main/docs/gyid-test-plan.md)（§8 含执行结果），
可视化总结见 [gyid-test-summary.html](https://github.com/huanghe2026/diliy.cn/gyid-test-summary/gyid-test-summary.html)。

关键数据：

| Phase | 覆盖 | 结果 |
|---|---|---|
| **A 基线** | go test -race / go build / npm build | 全 PASS |
| **B 加密核心** | 确定性 / 规范化 / confidence 分级 / 跨入口同 GyID | 全 PASS（发现 P0-DEF-01 并修复为 v2） |
| **C API 契约** | 32 个用例，覆盖 init/complete/me + 边界 + entry 路由 | 32 PASS / 0 FAIL |
| **D 安全** | JWT 篡改 / Challenge 重放 / 洪水 / 权限 / 日志泄露 | 4 PASS / 2 WARN（samhuang 被冒充 + 发现 username 白名单缺失） |
| **E 跨入口** | SSH 真密钥登录 + Web/Mobile curl 模拟 + 同因子同 GyID | 11 PASS / 2 脚本误报（人工复验 PASS） |
| **F 浏览器** | 静态 curl 验证 gyid-client.js + API_BASE | 17 PASS；交互式因环境 BLOCKED，但被 Phase C/E 覆盖 |
| **H 性能** | 服务器本地压测 | gyid-init 8206 QPS / p95 23ms；gyid-complete 零 SQLite 锁 |

### 7.3 活样本：samhuang 三 binding

```sql
sqlite> SELECT entry_type, substr(gyid,1,12), confidence, factor_count, last_seen
       FROM gyid_binding WHERE username='samhuang' ORDER BY last_seen;

entry   gyid(前12)  conf  factors  last_seen
────    ──────────  ────  ──────  ──────────────────────
ssh     8f2c63f87eb7 0.50      2  2026-12-08T01:11:57Z  ← Phase 1 SSH 真密钥
web     2e388f476ff0 0.70      6  2026-12-08T01:11:47Z  ← Phase E curl 模拟浏览器
web     341c2ee6c02b 0.40      4  2026-12-08T01:59:50Z  ← ★ N3 真实浏览器 quiz
```

三条 binding、三个不同 GyID、同一个 username、同一个 user_id（28）。

`last_seen` 独立刷新——Web 登录只刷新 Web binding，SSH 重登只刷新 SSH binding，
不会让 SSH 用户看到"被 Web 刷过"的假象。

新 binding 的 conf=0.40 低于 ChallengeThreshold（0.50）——这正是
"因子缺失不阻塞登录"的设计承诺在真实浏览器环境中的体现：
browser_use 虚拟环境 GPS 没完全启用，因子从 6 个降到 4 个，
confidence 从 0.70 降到 0.40，但登录**成功了**。

---

## 第八章：路线图与开放问题

### 8.1 挑战机制（Challenge-Based Authentication）

当前 confidence < ChallengeThreshold (0.50) 时只是 `need_challenge=true`，
**没有真的触发额外验证**。计划实现：

- **邮件 OTP**：新 binding 首次见到时，向用户注册邮箱发 6 位数 OTP
- **已有 session 确认**：在已登录设备上推送"这是你吗？"确认
- **DeviceCheck 第二因子**：让 iPhone 再出一次 DCAppAttest

这能缓解 D-01 暴露的"知道 username 就能建 binding"问题。

### 8.2 JWT 黑名单

引入 Redis 存 jti (JWT ID) + 24h TTL。手机丢了立刻 revoke。

### 8.3 Mobile 真机测试

把 gyid-mobile/ 复制到 Xcode / Android Studio，在真机上验证
DeviceCheck / Play Integrity 的实际因子值和 confidence 分布。

### 8.4 服务端因子独立观测

客户端自报的 GPS 可以用以下信号交叉验证：

- Cloudflare Radar / MaxMind GeoIP2（IP → 大致位置）
- 基站三角测量（运营商侧，需要 API 接入）
- 公开 WiFi BSSID 数据库（WiGLE 社区数据）

客户端 GPS 说"我在墨尔本"，IP 查出来在墨尔本附近 → 高置信度。
客户端 GPS 说"我在墨尔本"，IP 查出来在旧金山 → 低置信度 + 触发挑战。

### 8.5 Phishing 抗性增强

GyID 当前没有 domain binding。可选方案：

- 把 origin（浏览器）或 hostname（SSH）**以非哈希形式**作为 binding 的元数据，
  而不是哈希输入。这样服务端可以做"从非预期域名登录"的检查。
- 或者干脆接 FIDO2 的 credential 作为一个可选因子——
  如果你配了 FIDO2，就用它的 domain binding；没配就退化到 GyID 原生路径。

### 8.6 去中心化 master key

当前 master key 存在服务器本地磁盘上（0600）。
未来可以用 Shamir's Secret Sharing 把 key 切成 3 份，
分布在 3 台独立的服务端，启动时需要其中 2 份才能重建。
这样单台服务器被盗也拿不到完整 key。

---

## 参考资料

| # | 来源 | 引用点 |
|---|---|---|
| [1] | 罗马军团口令制度（史实） | §1.1 |
| [2] | Zou et al., *Password Guessing Using Large Language Models*, USENIX Security 2025 | §1.2 |
| [3] | FEPGuesser: Feedback-Information Enhanced Password Guesser, IEEE 2025 | §1.2 |
| [4] | ISACA, *Future-Proof Access: Overcoming Authentication Weaknesses With AI-Resistant Design*, 2026 | §1.2 |
| [5] | Verizon 2024 Data Breach Investigations Report | §1.2 |
| [6] | NIST SP 800-63B-4, *Digital Identity Guidelines: Authentication*, July 2025 | §1.3, §2.2 |
| [7] | FIDO Alliance, *Displace Password + OTP Authentication with Passkeys* (white paper) | §1.4 |
| [8] | ISO/IEC 9798-1:2010, *Information technology — Security techniques — Entity authentication — Part 1: General* | §2.2 |
| [9] | SURADAR, IETF draft — HMAC-based one-time HTTP authentication | §3.4 |
| [10] | ConSec: Privacy-Enhancing Context Authentication from Location-Sensitive Data, Sensors 2021 | §2.3 |
| [11] | PrivLocAuth: Enabling Location-Aware Cross-Domain UAV Authentication with ZKPs, Electronics 2025 | §5.1 |
| [12] | RIS-CLA: Reviving CSI-Based Continuous Location Authentication, IEEE S&P 2026 | §2.3 |

---

## 附录：开源协议声明

本白皮书及其关联的所有材料（设计文档、测试计划、参考实现、接入指南、
API 规范、部署脚本）受双层许可证约束：

- **非商业用途**：Creative Commons Attribution-NonCommercial-NoDerivatives
  4.0 International Public License（见同目录 [LICENSE](./LICENSE)）
- **商业用途**：**必须付费 + 与作者签署书面商业许可协议**，无论规模大小。
  商业用途包括将本技术纳入付费产品、为付费客户提供集成、用于商业决策依据、
  或创建商业竞争产品。商业许可不产生任何免费再授权权——
  即使是获得商业许可后创建的衍生作品，被第三方用于商业时仍需付费。
  申请方式：通过项目仓库的 Issue 或 PR 联系作者。

完整条款见 [LICENSE](./LICENSE)。冲突时以该文件为准。

**版权声明 © 2026 Sam Huang, Geoyuan Project. 保留所有权利。**

---

*GyID v2 · Geoyuan Identity · https://github.com/huanghe2026/diliy.cn*
