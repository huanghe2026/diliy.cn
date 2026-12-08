---
title: "GyID Whitepaper · A New Generation of Dynamic Identity"
layout: default
---

# GyID — A New Generation of Dynamic Identity Recognition

**Whitepaper v1.0 · 2026-12-08**

> *Abstract: In the age of artificial intelligence, passwords are becoming a fragile
> infrastructure that can be broken. This paper proposes GyID (Geoyuan Identity) —
> a password-independent dynamic identity scheme. GyID does not prove what you "know";
> it proves what kind of person you are *right now*. It feeds your username, device
> fingerprint, network location, geographic coordinates, photo album metadata and
> other contextual factors into an HMAC-SHA256 master key on the server side,
> generating a fresh, unpredictable yet stable 32-character hex identity hash on every
> login. Whenever any of these factors is replaced or missing, login is never blocked —
> identity only downgrades in confidence, it never disappears. This document records the
> theoretical origin, design details, security analysis and a complete evidence chain
> from a production open-source implementation.*

---

## Table of Contents

1. [Chapter 1. The End of Passwords — Authentication Crisis in the AI Era](#chapter-1-the-end-of-passwords--authentication-crisis-in-the-ai-era)
2. [Chapter 2. From "Know" to "Are" — Returning to the Essence of Human Identity Recognition](#chapter-2-from-know-to-are--returning-to-the-essence-of-human-identity-recognition)
3. [Chapter 3. GyID Dynamic Identity Hash Design](#chapter-3-gyid-dynamic-identity-hash-design)
4. [Chapter 4. Three-Entry Architecture](#chapter-4-three-entry-architecture)
5. [Chapter 5. Security Analysis and Threat Model](#chapter-5-security-analysis-and-threat-model)
6. [Chapter 6. Comparison with Existing Approaches](#chapter-6-comparison-with-existing-approaches)
7. [Chapter 7. Production Implementation Evidence](#chapter-7-production-implementation-evidence)
8. [Chapter 8. Roadmap and Open Questions](#chapter-8-roadmap-and-open-questions)
9. [References](#references)
10. [Appendix: License Statement](#appendix-license-statement)

---

## Chapter 1. The End of Passwords — Authentication Crisis in the AI Era

### 1.1 Three Thousand Years of Passwords

The "watchword" / "parole" in cryptography can be traced back to Roman Legion sentry
duty — only those who knew the daily secret word could enter the camp [1]. For two
thousand years, the fundamental logic of password authentication has not changed:

> Authentication = prove you know a string that no one else should know.

This logic, once digitized in the 20th century, became the identity infrastructure of
the Internet. But it has struggled with one structural problem from day one: humans
are bad at remembering secret strings, and bad at keeping them secret. Passwords are
more secure the longer and more complex they are — but harder to remember. The shorter
and simpler they are — the better to remember, the easier to crack.

### 1.2 AI Is Accelerating Password Death

Traditional password cracking (dictionary attacks, rainbow tables, Hashcat + GPU)
is common industry knowledge. But two papers published in 2024–2025 pushed this threat
to a new magnitude:

- **PASSLLM at USENIX Security 2025** [2]: A large language model fine-tuned with
  Low-Rank Adaptation generates 1,000 guesses per user after obtaining personal
  profile information (email, first name, birthday), with hit rates significantly
  above traditional rule-based methods. Model distillation further speeds it up 11.5x.

- **FEPGuesser at IEEE 2025** [3]: Combines natural language pre-trained models with
  Variational AutoEncoders, showing for the first time that parameter-efficient fine-
  tuning can simultaneously capture the semantics and statistical structure of passwords.

- **ISM 2026 industry report** [4] further notes: tools like PassGAN, trained on
  billions of leaked credentials using deep learning, no longer depend on language
  models' "generative ability" — they directly learn the distribution pattern of human
  passwords. **Attackers don't need to be smarter than you; they just need to have seen
  enough people like you.**

The Verizon 2024 Data Breach Investigations Report [5] shows that **80% of breaches
can be traced to weak or stolen credentials**. AI pushes this ratio higher while
driving attack costs lower.

### 1.3 New Position in NIST SP 800-63B-4

NIST SP 800-63B-4 (Digital Identity Guidelines · Authentication) published July 2025 [6]
contains several paradigm-shifting changes:

1. **Mandatory character complexity no longer recommended**. NIST explicitly states: do
   not mandate mixed case, digits, symbols, or periodic password changes (unless
   there is evidence of compromise).
2. **Single-factor password minimum length raised from 8 to 15 characters**.
3. **Phishing-resistant authentication (FIDO2/Passkeys) mandatory above AAL2**.
   SMS OTP no longer satisfies AAL2.

This is the official obituary of the password era. Government standards can no longer
trust passwords to carry authentication on their own. The question becomes — **FIDO2/Passkeys
are not applicable to everyone and every scenario**.

### 1.4 Blind Spots in Existing Passwordless Approaches

FIDO2/Passkeys [7] is the most mature passwordless approach, but it has structural blind
spots:

| Scenario | Passkeys Behavior |
|---|---|
| First login on new device | Needs additional entry (email / SMS / QR pairing) |
| SSH / command line | Native standard WebAuthn cannot cover; requires YubiKey or similar hardware |
| Anonymous / temporary identity | Passkeys require explicit registration; no support for "someone showing up without pre-registration can still log in" |
| Device loss | Multi-device synchronized passkeys have privacy risks; hardware key loss requires recovery flow |
| Low-trust scenarios | You must trust every Relying Party to correctly implement domain binding |

These blind spots are not bugs in FIDO2 — its design goal is strong phishing-resistant
authentication for financial-grade transactions on the Web. When the problem is "any
device, any entry, anytime can identify the same person", we need a **different
identity paradigm**.

---

## Chapter 2. From "Know" to "Are" — Returning to the Essence of Human Identity Recognition

### 2.1 How Humans Recognize a Person

When you pick up an old friend at the airport, you don't ask them for a secret phrase
only you two know. You simultaneously process:

- **Visual**: their face, walk, clothing
- **Auditory**: the timbre of their first words
- **Time / location**: they agreed to meet at this exit
- **Historical context**: this person always exits from this gate every time they travel
- **Behavioral patterns**: which hand they hold their luggage in, how they make calls

None of these are "secrets". But combining these non-secret, independently observable,
and sometimes missing signals together, you almost never misidentify. This is the core
of human recognition: **synthesis of multimodal context rather than verification of a
single secret**.

### 2.2 The Three Traditional Authentication Factors

NIST and ISO classify authentication factors into three categories [6][8]:

- **Something you know**: password, PIN, security questions → **fragile, stealable, inferable**
- **Something you have**: phone, hardware key, certificate → **can be lost or stolen**
- **Something you are**: biometrics, IP address, device characteristics → **hard to forge, but a single signal is insufficient**

The problem with the three-factor model is not that any one item is bad — but that they
are designed as **rigid thresholds that must exist, must be secret, must be correct**.
When any one of them fails (forgot password, lost phone, biometric changes due to injury),
the entire authentication fails.

### 2.3 GyID Paradigm Shift: Something You *Are Now*

GyID proposes a fourth class of identity signal — **dynamic contextual identity**:

> Identity is not a static secret string. It is a dynamic hash value jointly composed by
> multiple independent, potentially missing contextual factors. When the factor set is
> stable, identity is stable; when factors are missing, identity **does not disappear —
> it only downgrades in confidence**.

Formula of the paradigm:

```
Traditional:  Auth = f(secret)                   → must be correct
GyID:        Auth = f(key, username, [factors])   → factors may be missing, overall may degrade
```

This leads to a key design decision ([commit 24e98dc](https://github.com/huanghe2026/diliy.cn/commit/24e98dc)):

> **Entry type (SSH / Web / Mobile) does not enter the hash**. Reason: "I" am the same
> person across different entries. If entry entered the hash, the same person would get
> different GyIDs across entries — contradicting the principle that "device + factors
> define identity, entry is only a record."

### 2.4 The Philosophy of Factors

GyID factors fall into four categories:

| Class | Factors | Source | Stability |
|---|---|---|---|
| **Anchor** | username | User self-entry | Very high (user controls) |
| **Device** | ssh_pubkey_fp, browser_fp, device_uuid, DeviceCheck, ANDROID_ID | Device / protocol layer | High |
| **Network** | src_ip, bssid | TCP / router | Medium (IP changes) |
| **Environment** | gps, photo_exif_gps, hostname | Location / photo album | Medium-low (changes, may be missing) |

Key design: **The server cannot independently verify client-reported factors**. The browser
says "my GPS is at -37.8123, 144.9678" — the server has no way to know if that is true
unless you connect additional signal sources (Cloudflare Radar, cell tower triangulation,
WiFi fingerprints). The current GyID version chose **trust client reports + factor
canonicalization** (GPS truncated to 4 decimal places to eliminate jitter; IP leading
zeros removed to eliminate representation differences). This is an intentional tradeoff
— we will return to this point in the roadmap.

---

## Chapter 3. GyID Dynamic Identity Hash Design

### 3.1 Core Formula

GyID v2 (effective 2026-12-08):

```
canonical_string = "GYID:v2|u=<username>|f=<sorted_factors>"
GyID = HMAC-SHA256(master_key, canonical_string)[:16].hex()
     = 32 hexadecimal characters
```

**No `|e=<entry>`** — entry does not participate in the hash, and is only used for server
record and confidence weighting.

### 3.2 Factor Canonicalization

Canonicalization is the most easily overlooked but critical part of the GyID design.
Without it, `"192.168.001.010"` and `"192.168.1.10"` would produce different hashes;
"-37.812399" and "-37.812340" (same location, 5th decimal jitter) would also differ.
The [canonicalizeFactors()](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/gyid/gyid.go) function does three things:

| Factor | Canonicalization | Reason |
|---|---|---|
| **IP** | Manually strip leading zeros | `net.ParseIP()` may return nil for IPv4 with leading zeros |
| **GPS** | String truncation to 4 decimals | No `%04f` rounding, otherwise micro-jitter changes the hash |
| **SSH FP** | Lowercase + colons | That's how the protocol produces it |

GPS truncated to 4 decimal places ≈ 11-meter precision — sufficient for human location
recognition while eliminating natural GPS signal jitter (typically 5-15 meters).

### 3.3 Confidence Weighting

Each factor contributes differently to identity uniqueness. The [Weights](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/gyid/gyid.go) table defines:

| Factor | Weight | Meaning |
|---|---|---|
| ssh_pubkey_fp | 0.25 | Protocol-level strong identity; private key only you have |
| device_check (iOS) | 0.25 | Apple hardware-level device attestation |
| webauthn_cred | 0.25 | FIDO2 credential |
| device_id (Android) | 0.15 | ANDROID_ID / IDFV |
| src_ip | 0.20 | TCP-layer weak identity (not unique under NAT) |
| browser_fp | 0.10 | Canvas+WebGL+UA+TZ composite fingerprint |
| gps | 0.10 | Geographic coordinates |
| photo_exif_gps | 0.05 | Photo album EXIF metadata |
| entry bonus | +0.05 | Three-entry self-attestation bonus |

Final confidence = sum(weights of submitted factors) + entry bonus. This is the mechanism
behind "factors missing does not block login" — when confidence falls below
ChallengeThreshold = 0.50, **a future challenge mechanism will trigger additional
verification, but currently nothing blocks**.

### 3.4 Master Key

```
/opt/geoyuan-ssh/data/gyid_master.key
  ├─ Auto-generated on first SSH process startup
  ├─ API process reads same file via GEOYUAN_DATA_DIR env var
  ├─ Permission 0600, 32 bytes raw binary
  ├─ Rotation: 90-day dual-key transition
  └─ Purpose: HMAC-SHA256(GyID) + HS256(JWT)
```

SSH and API processes read **the same physical file** — this guarantees that across all
entries, same username + same factors → same HMAC → same GyID. If the key leaks, an
attacker could theoretically generate arbitrary GyIDs offline — but that requires
obtaining the key file itself, which no remote attacker can do (key is only on local
server disk with 0600 permissions).

### 3.5 Challenge Replay Prevention

To prevent GyID login requests from being replayed, the API implements a two-phase
protocol:

```
POST /api/v1/auth/gyid-init        {username} → {session_id, challenge, expires_in:120}
POST /api/v1/auth/gyid-complete    {session_id, challenge, username, factors} → {gyid, token}
```

Challenge is base64-encoded 16 random bytes, TTL 120 seconds, **one-time-use** — after
consumption, immediately deleted from map. A second complete with the same session_id+challenge
returns 401.

---

## Chapter 4. Three-Entry Architecture

### 4.1 Entry Overview

GyID's core promise is **three entries sharing one username anchor + one HMAC key
= one identity**.

```
 ┌─────────────┐   ┌─────────────┐   ┌─────────────┐
 │  SSH Entry  │   │  Web Entry  │   │ Mobile Entry│
 │    :22      │   │ Nginx /api  │   │  iOS/Android│
 └──────┬──────┘   └──────┬──────┘   └──────┬──────┘
        │                 │                 │
        │  (processes share gyid_master.key)│
        └─────────┬───────┴───────┬─────────┘
                  │               │
            geoyuan-ssh      geoyuan-api
                  │               │
                  └───────┬───────┘
                          │
                   SQLite WAL (single process)
                          │
               ┌──────────┴──────────┐
               │ gyid_registry       │ gyid_binding
               │  username anchor    │  GyID history
               └─────────────────────┘
```

### 4.2 SSH Entry

The earliest-implemented entry (Phase 1, commit 8944989). The server collects two
factors directly from the TCP connection and SSH protocol layer:

- `src_ip`: source IP taken directly from TCP connection
- `ssh_pubkey_fp`: fingerprint taken from the negotiated `ssh.PublicKey`

Hostname attempts reverse DNS lookup but does not block — failure results in missing
factor, confidence automatically degrades.

A new user's first login from Web/Mobile has no pubkey; the server automatically
creates a pending placeholder user (commit 7567850 discovered and fixed a bug where
user_id=0 caused registry.CreateRegistry to fail).

### 4.3 Web Entry (Two-Phase)

Web entry (Phase 2, commit 7567850) exposes 3 APIs:

| Endpoint | Method | Input | Output |
|---|---|---|---|
| `/api/v1/auth/gyid-init` | POST | `{username}` | `{session_id, challenge, expires_in}` |
| `/api/v1/auth/gyid-complete` | POST | `{session_id, challenge, username, factors}` | `{gyid, confidence, session_token, new_binding}` |
| `/api/v1/auth/me` | GET | Bearer JWT | `{username, gyid, bindings: [...]}` |

Complete factor list (collected by browser library [gyid-client.js](https://github.com/huanghe2026/diliy.cn/blob/main/public/gyid-client.js)):

| Factor | Source | Implementation |
|---|---|---|
| device_uuid | localStorage (generated once on first visit) | Persisted |
| browser_fp | Canvas + WebGL + Screen + UA + TZ | Composite fingerprint |
| gps | `navigator.geolocation` | Requires user consent |
| src_ip | Read from `X-Forwarded-For` | After Nginx proxy |
| hostname | `window.location.hostname` | Directly available |

### 4.4 Mobile SDK

iOS (Swift, Phase 3, commit 01d1d15):

```swift
// DeviceCheck / DCAppAttest — Apple hardware-level device attestation
// CLLocation — geographic coordinates
// PHPhotoLibrary / Media — photo album EXIF GPS (requires user consent)
// IDFV — vendor ID
```

Android (Kotlin):

```kotlin
// PlayIntegrity API — Google Play integrity attestation
// FusedLocationProviderClient — GPS
// MediaStore EXIF — photo album GPS
// BSSID — current router
// ANDROID_ID — device unique ID
```

Mobile SDK packages these factors as JSON, running **exactly the same**
`gyid-init → gyid-complete` protocol as Web entry — only the `entry_type` field
is `"mobile"` instead of `"web"`. The server does not distinguish processing
beyond confidence weighting table.

---

## Chapter 5. Security Analysis and Threat Model

### 5.1 Threat Model

| Attacker | Capability | Risk Under GyID |
|---|---|---|
| **Ordinary user / weak attacker** | Knows victim's username, can access same API | Cannot generate GyID offline (needs master key); online probing blocked by challenge replay prevention + rate-limiting |
| **Man-in-the-middle** | Can steal HTTP requests, session_id, challenge | Challenge is one-time-use; replay rejected; session_token is HS256 JWT, no key → no forgery |
| **Phishing site** | Imitates `diliy.cn`, induces user to submit factors | Unlike FIDO2, GyID has no domain binding — known gap; but GyID factors (GPS, browser_fp) are meaningless to the phisher |
| **Insider with server access** | Can read `/opt/geoyuan-ssh/data/gyid_master.key` | **Most dangerous scenario** —拿到key就能离线生成任意GyID。Mitigation: key file permission 0600 + HSM rotation |
| **Stolen device** | Has logged-in phone / SSH key | SSH key still valid; Web localStorage device_uuid can be cleared; no server-side binding revocation mechanism |
| **AI password cracking** | PassLLM / PassGAN | **Does not apply** — GyID has no "secret string"; AI cannot guess something that does not exist |

### 5.2 Risks of "Factors Missing Does Not Block"

D-01 probe ([commit 7d19870](https://github.com/huanghe2026/diliy.cn/commit/7d19870)) exposed an interesting risk:

> **Anyone who knows someone else's username can create new bindings for them.**

I submitted a complete Web factor set (but not samhuang's actual factors) under samhuang's
username — the API took samhuang's user_id (28) and created a new web binding with
confidence=0.40. This is not an injection bug — it is **the price of the design
commitment**:

> "Factors may be missing, any missing factor does not block login" → conversely,
> "anyone knowing a username can submit a seemingly reasonable factor set and not be blocked."

Mitigation strategies:

1. **Challenge mechanism** (planned): confidence < 0.50 triggers additional verification
   (email OTP / second DeviceCheck / existing session push)
2. **First-entry binding requires explicit authorization** (planned): first time a new entry
   is seen, require user confirmation from an already-authenticated entry
3. **Server-side independent factor observation** (future): connect Cloudflare Radar /
   cell tower triangulation / WiFi fingerprint DBs → cross-check client-reported vs server-
   observed factors

### 5.3 JWT Security

- **Signature**: HS256, key = master key (shared with HMAC)
- **Validity**: 1 hour
- **Tampering detection**: changed signature or `alg:none` rejected by `jwt.Verify()`
- **No blacklist** (planned): cannot revoke if device stolen — unless waiting for expiry or key rotation

---

## Chapter 6. Comparison with Existing Approaches

| Dimension | GyID v2 | FIDO2/Passkeys | OAuth 2.0 + JWT | Biometrics |
|---|---|---|---|---|
| **Requires secret string** | ❌ | ❌ (hardware / biometric unlock) | ✅ (secret) | ❌ |
| **Requires hardware** | ❌ | ✅ (hardware key or hardware-bound) | ❌ | ✅ (sensor) |
| **First login on new device** | Direct use | Needs extra pairing flow | Needs secret | Needs biometric enrollment |
| **Anonymous / temporary identity** | ✅ (new username auto-creates) | ❌ (needs explicit registration) | ✅ | ❌ |
| **Device loss** | Clear localStorage, gone | Sync risk or recovery flow | Secret leak | Biometrics irrevocable |
| **AI password cracking applies** | ❌ No password | ❌ No password | ⚠️ Secret | ❌ |
| **SSH / CLI coverage** | ✅ Native | ⚠️ Needs YubiKey | ✅ | ❌ |
| **Missing factors non-blocking** | ✅ Core design | N/A | N/A | ❌ (fail = fail) |
| **Confidence concept** | ✅ | N/A | N/A | ❌ |
| **Phishing resistance** | ⚠️ No domain binding | ✅ Domain-scoped | ⚠️ | ✅ |
| **Standardization** | Research prototype | W3C / FIDO Alliance | RFC 6749 | ISO/IEC 19794 |
| **Implementation complexity** | Low (HMAC + SQLite) | High (hardware + protocol stack) | Medium | High |

GyID's core advantages are **consistency across multiple entries + missing factors
non-blocking + zero hardware dependency**. These advantages are also disadvantages —
no hardware binding means no hardware-level security guarantee; no domain binding means
no FIDO2-style phishing resistance.

This is not replacement, but **complement**. A mature system can have both:

- GyID as fast lane for daily login (proceeds directly when confidence is sufficient)
- FIDO2 as second factor for sensitive operations
- Biometrics as device attestation on mobile

---

## Chapter 7. Production Implementation Evidence

### 7.1 Code and Deployment

| Layer | Location | Service |
|---|---|---|
| HMAC core | [gyid/internal/gyid/gyid.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/gyid/gyid.go) | Shared by SSH + API |
| Store | [gyid/internal/store/store_gyid.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/internal/store/store_gyid.go) | SQLite WAL |
| API | [gyid/cmd/api/main.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/cmd/api/main.go) | `:3002`, systemd `geoyuan-api` |
| SSH | [gyid/main.go](https://github.com/huanghe2026/diliy.cn/blob/main/ssh/main.go) | `:22`, systemd `geoyuan-ssh` |
| Browser lib | [public/gyid-client.js](https://github.com/huanghe2026/diliy.cn/blob/main/public/gyid-client.js) | Pure vanilla JS 11.7KB zero deps |
| Mobile iOS | [gyid-mobile/ios/](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/ios) | Swift SPM |
| Mobile Android | [gyid-mobile/android/](https://github.com/huanghe2026/diliy.cn/tree/main/gyid-mobile/android) | Kotlin Gradle |

Production deployment: Aliyun Singapore, Nginx reverse proxy, three services managed
by systemd.

### 7.2 Test Plan and Results

Complete test plan at [docs/gyid-test-plan.md](https://github.com/huanghe2026/diliy.cn/blob/main/docs/gyid-test-plan.md) (§8 contains execution results),
visual summary at [gyid-test-summary.html](https://github.com/huanghe2026/diliy.cn/gyid-test-summary/gyid-test-summary.html).

Key data:

| Phase | Coverage | Result |
|---|---|---|
| **A Baseline** | go test -race / go build / npm build | All PASS |
| **B Crypto Core** | Determinism / canonicalization / confidence grading / cross-entry same GyID | All PASS (found P0-DEF-01 and fixed as v2) |
| **C API Contract** | 32 test cases, covering init/complete/me + boundaries + entry routing | 32 PASS / 0 FAIL |
| **D Security** | JWT tamper / Challenge replay / flood / permissions / log leakage | 4 PASS / 2 WARN (samhuang impersonated + username whitelist gap found) |
| **E Cross-Entry** | Real SSH key login + Web/Mobile curl simulation + same factors → same GyID | 11 PASS / 2 script false positives (manually verified PASS) |
| **F Browser** | Static curl verification gyid-client.js + API_BASE | 17 PASS; interactive blocked by environment, covered by Phase C/E |
| **H Performance** | Server-local benchmark | gyid-init 8206 QPS / p95 23ms; gyid-complete zero SQLite lock |

### 7.3 Living Sample: samhuang Three Bindings

```sql
sqlite> SELECT entry_type, substr(gyid,1,12), confidence, factor_count, last_seen
       FROM gyid_binding WHERE username='samhuang' ORDER BY last_seen;

entry   gyid(前12)  conf  factors  last_seen
────    ──────────  ────  ──────  ──────────────────────
ssh     8f2c63f87eb7 0.50      2  2026-12-08T01:11:57Z  ← Phase 1 SSH real key
web     2e388f476ff0 0.70      6  2026-12-08T01:11:47Z  ← Phase E curl simulated browser
web     341c2ee6c02b 0.40      4  2026-12-08T01:59:50Z  ← ★ N3 real browser quiz
```

Three bindings, three different GyIDs, one username, one user_id (28).

`last_seen` refreshes independently — Web login only refreshes Web binding, SSH re-login
only refreshes SSH binding. SSH users never see "refreshed by Web".

The new binding's conf=0.40, below ChallengeThreshold (0.50) — this is the design promise
"factors missing does not block login" in action: the browser_use virtual environment
didn't fully enable GPS, factors dropped from 6 to 4, confidence dropped from 0.70 to
0.40, but login **succeeded**.

---

## Chapter 8. Roadmap and Open Questions

### 8.1 Challenge-Based Authentication

Currently when confidence < ChallengeThreshold (0.50), the response is just
`need_challenge=true` — **no actual additional verification is triggered**. Planned:

- **Email OTP**: First time a new binding is seen, send 6-digit OTP to user's registered email
- **Existing session confirmation**: Push a "Is this you?" confirmation on an already-logged-in device
- **Second DeviceCheck factor**: Have the iPhone issue another DCAppAttest

This mitigates the "know username, create binding" exposure from D-01.

### 8.2 JWT Blacklist

Introduce Redis storing jti (JWT ID) + 24h TTL. Phone lost → instant revoke.

### 8.3 Real Mobile Device Testing

Copy gyid-mobile/ to Xcode / Android Studio and verify actual DeviceCheck / Play
Integrity factor values and confidence distribution on real devices.

### 8.4 Server-Side Independent Factor Observation

Client-reported GPS can be cross-checked with:

- Cloudflare Radar / MaxMind GeoIP2 (IP → approximate location)
- Cell tower triangulation (carrier-side, needs API access)
- Public WiFi BSSID database (WiGLE community data)

Client GPS says "I'm in Melbourne", IP lookup says Melbourne nearby → high confidence.
Client GPS says "I'm in Melbourne", IP lookup says San Francisco → low confidence + challenge.

### 8.5 Phishing Resistance Enhancement

GyID currently has no domain binding. Options:

- Include origin (browser) or hostname (SSH) **as binding metadata, not hash input**.
  Server can then detect "login from unexpected domain" as a check.
- Or integrate FIDO2 credential as an optional factor — if configured, use its domain
  binding; if not, fall back to GyID native path.

### 8.6 Decentralized Master Key

Currently master key sits on local server disk (0600). Future: use Shamir's Secret Sharing
to split the key into 3 shares distributed across 3 independent servers, require 2 of 3
to reconstruct at startup. Single server theft cannot retrieve the full key.

---

## References

| # | Source | Cited in |
|---|---|---|
| [1] | Roman legion watchword system (historical fact) | §1.1 |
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

## Appendix: License Statement

This whitepaper and all related materials (design documents, test plan, reference
implementation, API specification, deployment scripts) are subject to a dual-layer
license — complete terms at [LICENSE](./LICENSE) (same directory).

- **Non-commercial use**: Creative Commons Attribution-NonCommercial-NoDerivatives
  4.0 International Public License, free
- **Commercial use**: **Must pay a fee + sign a written commercial license agreement with
  the author, regardless of scale**. Commercial use includes integrating this technology
  into paid products, providing integration for paying clients, using as formal basis
  for commercial decisions, or creating competing products. Commercial licenses do not
  grant any free sub-licensing rights — even derivative works created after obtaining a
  commercial license still require payment when used commercially by third parties.
  Application: contact author through project repository Issues or PRs.

For full terms see [LICENSE](./LICENSE). In case of conflict, that file takes precedence.

**Copyright © 2026 Sam Huang, Geoyuan Project. All rights reserved.**

---

*GyID v2 · Geoyuan Identity · https://github.com/huanghe2026/diliy.cn*
