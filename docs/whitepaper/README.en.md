---
title: "GyID — Dynamic Identity via Contextual HMAC Hash (v2)"
layout: default
---

# GyID — A Contextual HMAC-Based Dynamic Identity Scheme

**Technical Whitepaper v2.0 · December 2026**

> **Abstract.** Password-based authentication — the dominant Internet identity primitive for four decades — is structurally fragile in the face of AI-driven credential-guessing attacks. Contemporary passwordless standards (FIDO2/WebAuthn, Passkeys) address this for web scenarios with phishing-resistant hardware-bound authenticators, but introduce rigid registration requirements, hardware dependency, and domain-binding constraints that limit their applicability across SSH, mobile, anonymous, and multi-entry contexts. This paper presents **GyID (Geoyuan Identity)**, a password-independent dynamic identity paradigm in which authentication is not modeled as "proving a secret" but as "presenting a coherent set of contextual factors." GyID computes identity as `HMAC-SHA256(K, "GYID:v2|u=<username>|f=<canonicalized_factors>")[:16]`, producing a deterministic 128-bit identity fingerprint whenever the server's master key, username, and factor set remain stable. Factors may be missing, mismatched, or downgraded — login never blocks, only a **confidence score** degrades. The scheme supports three entry modalities (SSH, Web, Mobile) sharing one HMAC key and one username anchor, such that the same physical device yields the same GyID across all entries. We present the cryptographic design, canonicalization rules, confidence-weighting model, three-entry architecture, a STRIDE-based security analysis, a structured comparison with FIDO2/Passkeys/OAuth/biometrics, and a complete production evidence chain from an open-source implementation deployed on a public server.

**Keywords:** Contextual authentication, dynamic identity, HMAC-SHA256, factor canonicalization, confidence-weighted authentication, passwordless, SSH authentication, implicit authentication.

---

## Table of Contents

1. [1 Introduction](#1-introduction)
2. [2 Related Work and Paradigm Shift](#2-related-work-and-paradigm-shift)
3. [3 GyID v2 Design](#3-gyid-v2-design)
4. [4 Three-Entry Architecture](#4-three-entry-architecture)
5. [5 STRIDE Security Analysis](#5-stride-security-analysis)
6. [6 Comparison with Authentication Standards](#6-comparison-with-authentication-standards)
7. [7 Production Implementation and Evaluation](#7-production-implementation-and-evaluation)
8. [8 Limitations and Roadmap](#8-limitations-and-roadmap)
9. [References](#references)
10. [Appendix A · Canonicalization Specification](#appendix-a--canonicalization-specification)
11. [Appendix B · License Statement](#appendix-b--license-statement)

---

## 1 Introduction

### 1.1 The Structural Failure of Passwords

The password as an authentication primitive dates to Roman Legion sentry duty, where only those privy to a daily watchword could enter the camp. Digitized in the twentieth century, the fundamental invariant remained unchanged:

> **Authentication = demonstrate knowledge of a secret string that nobody else knows.**

This invariant has coexisted with two tensions since its digital inception: (1) the longer and more complex the password, the harder it is to remember; and (2) the more widely a password is used, the more vulnerable it becomes to credential-stuffing and breach propagation. These tensions are not implementation bugs — they are inherent to any secret-knowledge paradigm [1].

### 1.2 AI-Driven Credential Guessing

Traditional password-cracking techniques (rule-based masks, rainbow tables, GPU-accelerated hashcat) are well-documented. Recent advances have elevated this threat by an order of magnitude:

- **PASSLLM (USENIX Security 2025)** [2] fine-tunes a large language model with Low-Rank Adaptation (LoRA) on leaked credential corpora, generating ~1,000 candidate passwords per user from profile metadata (email, first name, birthdate). Distilled variants are 11.5× faster.
- **FEPGuesser (IEEE 2025)** [3] combines pre-trained language models with Variational AutoEncoders to simultaneously capture password semantics and statistical structure — the first demonstration that parameter-efficient fine-tuning suffices for high-accuracy guessing.
- **PassGAN-family models** generate billions of candidate credentials without depending on language-model "generative capability"; they directly learn the distribution of human-chosen passwords from breach data [4].

The Verizon 2024 Data Breach Investigations Report [5] attributes **80% of breaches to weak or stolen credentials**. AI-driven attacks push this ratio higher while driving attacker costs lower.

### 1.3 NIST's Implicit Obituary

NIST SP 800-63B-4 (Digital Identity Guidelines — Authentication, July 2025) [6] codifies three paradigm-shifting decisions:

1. **Character-complexity rules deprecated.** Mixed-case/digit/symbol mandates, periodic password rotation, and password-history locks are explicitly discouraged unless compromise is suspected.
2. **Single-factor password minimum length raised from 8 → 15 characters.**
3. **Phishing-resistant authenticators (FIDO2/Passkeys) mandatory for AAL2 and above.** SMS OTP no longer satisfies AAL2.

Government standards can no longer trust passwords to carry authentication alone.

### 1.4 Blind Spots in FIDO2/Passkeys

FIDO2/WebAuthn [7] and its consumer-facing deployment Passkeys are the most mature passwordless alternative. Their design target — strong phishing-resistant authentication for financial-grade web transactions — leaves several structural gaps:

| Scenario | FIDO2/Passkeys Behavior |
|---|---|
| First login on new device | Requires secondary out-of-band registration flow (email/SMS/QR pairing) |
| SSH / command-line | No native WebAuthn binding; requires YubiKey or similar hardware token |
| Anonymous / ephemeral identity | Requires explicit enrollment; no path for "someone appearing without prior registration to be authenticated" |
| Device loss | Multi-device passkey sync carries privacy exposure; hardware-key loss requires structured recovery |
| Low-trust Relying Parties | Each RP must correctly implement domain binding — misimplementation negates phishing resistance |

These are not FIDO2 bugs. They reflect the standard's explicit design choices. When the problem statement is "any device, any entry, any time should be able to authenticate the same person," a **different identity paradigm** is needed.

---

## 2 Related Work and Paradigm Shift

### 2.1 Existing Authentication Factor Taxonomy

NIST SP 800-63B and ISO/IEC 9798-1 [6][8] classify authentication into three classical factor classes:

| Factor Class | Examples | Failure Mode |
|---|---|---|
| **Something you know** | Password, PIN, security question | Forgettable, stealable, inferable by AI |
| **Something you have** | Phone, hardware key, X.509 certificate | Lost, stolen, cloned |
| **Something you are** | Fingerprint, face, DNA | Irrevocable when compromised; single-signal insufficiency |

The limitation of this taxonomy is that each class is modeled as a **rigid threshold**: the factor must exist, must be correct, and must remain secret. When any factor fails, authentication fails entirely.

### 2.2 Implicit and Contextual Authentication

Academic work on **implicit authentication** — deriving identity from passive behavioral signals — dates to the early 2010s (Keystroke dynamics, gait recognition, touch-screen patterns). **Contextual authentication** adds environmental signals:

- ConSec (Sensors 2021) [9] proposes continuous authentication from location-sensitive data, but does not specify a cryptographic binding mechanism.
- PrivLocAuth (Electronics 2025) [10] uses zero-knowledge proofs for location-aware cross-domain UAV authentication; its ZKP construction is computationally heavy and unsuitable for lightweight client libraries.
- RIS-CLA (IEEE S&P 2026) [11] revisits channel-state-information-based location authentication — accurate to sub-meter precision but requires controlled RF environment.

None of these schemes address the multi-entry, cross-channel identity-unification problem that GyID targets.

### 2.3 GyID's Paradigm: Something You *Are Now*

GyID introduces a fourth factor class — **dynamic contextual identity** — that is:

- **Deterministic**: Given the same HMAC key, username, and canonicalized factor set, GyID is always identical.
- **No-secret**: Factors are not secrets. GPS coordinates, browser fingerprint, device ID, SSH public-key fingerprint — none require confidentiality as a design premise.
- **Factor-set tolerant**: Missing or mismatched factors never block authentication. They degrade a **confidence score**, but identity does not vanish.
- **Entry-agnostic**: SSH/Web/Mobile entries produce the same GyID when the underlying device and environment are identical.

```
Traditional:  Auth = verify(secret)                   → binary: pass or fail
GyID:        Auth = HMAC(K, username, [factors])       → continuous confidence score
```

The entry-agnosticism principle is a deliberate design decision: "I am the same person whether I authenticate via SSH, Web, or Mobile." Including entry type in the hash would fragment identity across channels.

---

## 3 GyID v2 Design

### 3.1 Core Formula

GyID v2 (effective 2026-12-08):

```
canonical_string = "GYID:v2|u=<username>|f=<sorted(factor_k=v pairs)>"
GyID = HMAC-SHA256(master_key, canonical_string)[:16]
     = 128-bit output, represented as 32 hexadecimal characters
```

**Entry type (`SSH`/`Web`/`Mobile`) does not participate in the hash.** It is recorded as server-side metadata and used only for confidence-weighting adjustments.

### 3.2 Cryptographic Choice: HMAC-SHA256

Several design points justify HMAC-SHA256 as the GyID construction:

| Property | Rationale |
|---|---|
| **Determinism** | Given identical key + message, output is always identical — required for stable identity across sessions |
| **Keyed MAC, not hash** | A plain SHA-256 over public factors would produce the same value for any two observers. HMAC binds the output to a server-secret key, making offline GyID derivation infeasible without compromise |
| **SHA-256 security** | Provides 128-bit collision resistance and 256-bit preimage resistance. For HMAC, the effective security is bounded by `min(key_length, output_length)` — our 256-bit key → 128-bit security (we truncate to 128 bits of output) |
| **Truncation** | Truncating HMAC-SHA256 to 128 bits does not cryptographically weaken HMAC (cf. NIST SP 800-107, "HMAC Security for Truncated Outputs"). It reduces lookup space for any online guessing attack, but GyID factors (device fingerprint, GPS, etc.) already provide >128 bits of entropy in aggregate, making pure-GyID guessing infeasible |
| **No randomness per login** | This is critical: GyID *must* be stable across sessions for the same device + environment. Randomized MAC constructions (e.g., KMAC with randomized domain separation) would defeat the stability requirement |

Alternative constructions considered and rejected:

- **KMAC-256**: More modern, but NIST SP 800-185 was finalized in 2024 and has less deployment experience. HMAC-SHA256 has 20+ years of battle-tested production use.
- **Poly1305**: Message-authentication-code, not a keyed hash. Requires a nonce and is designed for one-shot integrity, not deterministic identity derivation.
- **ECDSA / Ed25519 signatures**: Asymmetric, non-deterministic (unless RFC 6979), and computationally heavy on constrained mobile devices.

### 3.3 Factor Canonicalization

Canonicalization is the most error-prone and security-critical component of GyID. Without it, semantically equivalent factor values ("192.168.001.010" vs "192.168.1.10"; "-37.812399" vs "-37.812340") would produce different hashes. The implementation (`canonicalizeFactors()`) enforces the rules in **Appendix A**.

| Factor | Rule | Rationale |
|---|---|---|
| IPv4 address | Manually strip leading zeros before conversion | Go's `net.ParseIP()` returns `nil` for malformed-but-equivalent representations |
| GPS coordinates | String-truncate to 4 decimal places; do **not** use `%04f` rounding | Truncation (floor or ceiling) eliminates micro-jitter from GPS signal; rounding at 4 decimals can cause hash jumps at boundary values |
| SSH public-key fingerprint | Lowercase + colon-separated | OpenSSH protocol outputs `sha256:aA:BB:cc:...` — canonicalizing ensures hash consistency regardless of client display |

GPS truncated to 4 decimal places ≈ 11-meter precision. This is sufficient for human-location recognition while being robust against natural GPS drift (typically 5-15 meters on consumer devices).

### 3.4 Confidence Weighting

Each factor contributes differently to identity uniqueness. The weights below reflect cryptographic strength and observability:

| Factor | Weight | Class | Source |
|---|---|---|---|
| `ssh_pubkey_fp` | 0.25 | Protocol | SSH public-key negotiation (private-key secret) |
| `device_check` (iOS) | 0.25 | Hardware | Apple DCAppAttest |
| `webauthn_cred` | 0.25 | Hardware | FIDO2 credential assertion |
| `device_id` (Android) | 0.15 | Device | ANDROID_ID / IDFV |
| `src_ip` | 0.20 | Network | TCP connection / `X-Forwarded-For` |
| `browser_fp` | 0.10 | Device | Canvas + WebGL + Screen + UA + timezone composite |
| `gps` | 0.10 | Environment | `navigator.geolocation` |
| `photo_exif_gps` | 0.05 | Environment | Photo album EXIF metadata |
| Entry bonus | +0.05 | — | Three-entry self-attestation |

Final confidence = `sum(weights of submitted factors) + entry_bonus`. When confidence falls below `ChallengeThreshold = 0.50`, a future challenge mechanism will trigger supplementary verification (§8.1). The current implementation logs `need_challenge=true` but does **not** block — factors-missing-never-blocks is a deliberate design choice.

### 3.5 Master Key Management

The GyID master key (`gyid_master.key`) is the single root of trust:

```
Location:    /opt/geoyuan-ssh/data/gyid_master.key
Size:        32 bytes (256 bits) raw binary
Permissions: 0600 owner geoyuan:geoyuan
Rotation:    Planned 90-day dual-key transition (§8.6)
Shared by:   SSH daemon + API server (same physical file via GEOYUAN_DATA_DIR env var)
Used for:    HMAC-SHA256 (GyID derivation) + HS256 (session JWT signing)
```

The SSH daemon and API process **must read the same physical file**. This invariant guarantees that across all entries, identical username + identical canonicalized factors → identical HMAC → identical GyID.

If the key is compromised, an attacker could theoretically generate arbitrary GyIDs offline. However:

- Remote exfiltration is infeasible — the key is never exposed over the network.
- Local exfiltration requires filesystem access as the `geoyuan` user, which implies host compromise equivalent to full system takeover.
- Rotation mitigates: after key rotation, all previously-derived GyIDs are no longer stable against the new key — effectively invalidating old bindings (§8.6 addresses the graceful-transition mechanism).

### 3.6 Challenge-Response Replay Prevention

A two-phase API protocol prevents login-request replay:

```
POST /api/v1/auth/gyid-init
  Input:  { username }
  Output: { session_id, challenge (base64 of 16 random bytes), expires_in: 120 }

POST /api/v1/auth/gyid-complete
  Input:  { session_id, challenge, username, factors, entry_type }
  Output: { gyid, confidence, session_token (JWT), new_binding }
```

The challenge is **one-time-use**: immediately after successful consumption, it is deleted from the server map. A second `gyid-complete` with the same `session_id`+`challenge` returns HTTP 401. TTL of 120 seconds bounds the replay window.

---

## 4 Three-Entry Architecture

### 4.1 Principle

GyID's core promise: **three entry modalities sharing one username anchor + one HMAC key = one identity**.

```
 ┌─────────────┐   ┌─────────────┐   ┌─────────────┐
 │  SSH Entry  │   │  Web Entry  │   │ Mobile Entry│
 │    :22      │   │ Nginx /api  │   │  iOS/Android│
 └──────┬──────┘   └──────┬──────┘   └──────┬──────┘
        │                 │                 │
        │  (all processes read gyid_master.key)
        └─────────┬───────┴───────┬─────────┘
                  │               │
            geoyuan-ssh      geoyuan-api
                  │               │
                  └───────┬───────┘
                          │
                   SQLite WAL mode
                          │
               ┌──────────┴──────────┐
               │ gyid_registry       │ gyid_binding
               │  username anchor    │  GyID history per user
               └─────────────────────┘
```

### 4.2 SSH Entry

Factors collected from the SSH protocol layer and TCP connection:

| Factor | Source |
|---|---|
| `src_ip` | `net.Conn.RemoteAddr()` |
| `ssh_pubkey_fp` | `ssh.PublicKey.Fingerprint()` (SHA-256) |
| `hostname` | Reverse DNS lookup (optional, never blocking) |

First login from Web/Mobile (no SSH pubkey) auto-creates a pending-placeholder user entry. SSH factors are cryptographic protocol-level signals, making this the highest-confidence entry (max confidence = 0.55 for SSH-only, vs 0.75 for a fully-equipped Web browser).

### 4.3 Web Entry

Three HTTP endpoints, all under `/api/v1/auth/`:

| Endpoint | Input | Output |
|---|---|---|
| `POST gyid-init` | `{ username }` | `{ session_id, challenge, expires_in }` |
| `POST gyid-complete` | `{ session_id, challenge, username, factors, entry_type }` | `{ gyid, confidence, session_token, new_binding }` |
| `GET me` | Bearer JWT | `{ username, gyid, bindings: [...] }` |

The browser client (`gyid-client.js`, vanilla JS, 11.7 KB, zero dependencies) collects:

| Factor | Implementation |
|---|---|
| `device_uuid` | `localStorage`, generated once on first visit |
| `browser_fp` | SHA-256 of [Canvas fingerprint + WebGL vendor/renderer + screen dimensions + UserAgent + timezone] |
| `gps` | `navigator.geolocation` (requires user consent) |
| `src_ip` | Server reads from `X-Forwarded-For` (Nginx proxy) |
| `hostname` | `window.location.hostname` |

### 4.4 Mobile SDK

iOS (Swift, SPM):

```
DCAppAttestGenerator  → DeviceCheck (hardware attestation)
CLLocationManager     → GPS coordinates
PHPhotoLibrary        → Photo album EXIF GPS (user consent required)
IDFV                  → Vendor-scoped device identifier
```

Android (Kotlin, minSdk 26):

```
PlayIntegrity API           → Google Play integrity attestation
FusedLocationProviderClient → GPS
MediaStore EXIF             → Photo album GPS
BSSID                       → Current access-point MAC address
ANDROID_ID                  → Device unique ID
```

Mobile SDK runs **exactly the same** `gyid-init → gyid-complete` protocol as Web. Only the `entry_type` field differs (`"mobile"` / `"ios"` / `"android"`). Server-side processing is uniform across entries — only confidence weights adjust.

---

## 5 STRIDE Security Analysis

This section analyzes GyID against the **STRIDE** threat model (Spoofing, Tampering, Repudiation, Information Disclosure, Denial of Service, Elevation of Privilege).

### 5.1 Spoofing

| Attack | Analysis | Mitigation |
|---|---|---|
| **Username impersonation** | Knowing only a victim's username, an attacker can submit an arbitrary factor set and receive a new binding. This is the **factor-set-tolerance design tradeoff** — factors missing does not block, so an attacker's seemingly-reasonable factor set also does not block. | (1) **Challenge threshold**: confidence < 0.50 will soon trigger supplementary verification (email OTP, existing-session confirmation). (2) **First-entry authorization**: planned — new entries require confirmation from an already-authenticated entry before being treated as primary. (3) **Independent factor verification**: future — cross-check client-reported GPS/IP against server-observable signals. |
| **SSH key impersonation** | Attacker steals victim's SSH private key. | SSH public-key authentication is orthogonal to GyID — GyID binds to the negotiated public key's fingerprint. Private-key theft remains a standard key-management problem, not a GyID-specific vulnerability. The stolen-key GyID will match exactly one binding; revocation requires key-rotation or GyID master-key rotation. |
| **Browser fingerprint cloning** | Attacker reproduces victim's Canvas + WebGL + UA + TZ composite fingerprint. | Browser fingerprinting is well-known to be cloneable. GyID addresses this by (a) not assigning it the highest weight (0.10 out of max 1.00), and (b) requiring additional factors (GPS, IP) for a plausible binding. A perfectly cloned browser fingerprint alone cannot construct a GyID — it must be combined with the master key. |

### 5.2 Tampering

| Attack | Analysis | Mitigation |
|---|---|---|
| **HMAC output forgery** | Without the master key, computing the correct GyID from arbitrary username + factors. | **Infeasible.** HMAC-SHA256 with a 256-bit key provides 128-bit security against MAC forgery. The key is never transmitted over the network; it resides only on the server's local disk. |
| **Factor injection** | Inserting additional factors into an existing GyID binding to escalate confidence. | HMAC is deterministic over the sorted factor set. Adding or removing any factor changes the canonical string, producing a **different** GyID — not an escalation of the same identity. |
| **JWT tampering** | Modifying the session token to impersonate another user or elevate scope. | HS256 signature using the same 256-bit master key. `alg:none` rejection, signature verification on every request. JWT has 1-hour validity; no blacklist (§8.2). |

### 5.3 Repudiation

| Attack | Analysis | Mitigation |
|---|---|---|
| **Attacker denies submitting a given GyID** | Because GyID is deterministic from public factors + server-secret key, a user could disavow any binding — "that GyID could have been generated by anyone who observed my factors." | **Server-side HMAC binding is non-repudiable.** Only the server knows the master key. A GyID appearing in the binding table proves that the server accepted that username + factor set at some time. However, this does **not** prove that the user *intentionally* submitted that factor set — the factor-set-tolerance design leaves open the possibility of forced/coerced submissions. |
| **Challenge replay non-repudiation** | Challenge is one-time-use; server records which session_ids have been consumed. | Server-maintained `gyid_binding` table with timestamp provides an audit trail for forensic analysis. |

### 5.4 Information Disclosure

| Attack | Analysis | Mitigation |
|---|---|---|
| **Master-key leak** | Attacker reads `/opt/geoyuan-ssh/data/gyid_master.key`. | **The most dangerous attack surface.** Mitigations: (a) `chmod 0600`, owned by `geoyuan:geoyuan`; (b) key never transmitted over the network; (c) HSM / KMS integration planned; (d) Shamir's Secret Sharing key splitting across 3 servers (§8.6). |
| **Username enumeration** | Attacker probes gyid-init with common usernames to see which ones auto-create vs return "existing." | **By design, there is no difference.** New and existing usernames receive identical `session_id + challenge` responses. The binding is created server-side; no API response reveals existence. |
| **Factor leakage via JWT** | Session token contains username; if leaked, attacker can continue accessing `/me`. | 1-hour validity; bearer token scope is limited to the authenticated user's own bindings. No server-side blacklist (planned §8.2). |

### 5.5 Denial of Service

| Attack | Analysis | Mitigation |
|---|---|---|
| **Master-key rotation mass-invalidation** | After a key rotation, all previously-derived GyIDs are no longer stable against the new key — effectively invalidating every binding. | Planned dual-key transition: during a grace period (e.g., 30 days), the server accepts HMACs computed with both old and new keys, then permanently retires the old key. |
| **Challenge flood** | Attacker submits thousands of unique `username` values to exhaust the session/challenge map. | Currently **not rate-limited** — this is a known gap. Planned: per-IP + per-username rate limiting on `gyid-init`. |
| **SQLite write contention** | Concurrent `gyid-complete` requests on the same username could cause WAL contention. | Production data (§7.2, Phase H) shows zero SQLite lock events under realistic load. SQLite WAL mode handles concurrent reads + serializable writes efficiently for single-process workloads. |

### 5.6 Elevation of Privilege

| Attack | Analysis | Mitigation |
|---|---|---|
| **Confidence escalation via factor addition** | Attacker starts with a legitimately-obtained low-confidence binding and somehow raises it. | Impossible. HMAC is deterministic. Adding factors produces a **new** GyID (different canonical string), not a confidence-updated old GyID. Confidence is associated with each unique binding, not elevated within a binding. |
| **Cross-entry binding conflation** | SSH entry creates a binding; Web entry separately creates another; attacker claims they are the same. | Each binding records its own GyID + factor set + timestamp. Cross-binding correlation requires server-side logic (e.g., "same device_uuid across entries → possible cross-binding"). Such correlation is informational, not authoritative — it does not grant access to a different binding's privileges. |

### 5.7 Phishing Resistance (Known Gap)

Unlike FIDO2/WebAuthn, GyID has **no domain binding**. A phishing site hosting a rogue `gyid-init`/`gyid-complete` endpoint could collect client-reported factors and relay them to the legitimate API. GyID factors (GPS, browser_fp, device_uuid) are **mostly meaningless to the phisher** — they cannot be replayed to extract sensitive data — but the absence of domain binding remains a recognized weakness. Mitigations are discussed in §8.5.

---

## 6 Comparison with Authentication Standards

### 6.1 Structured Feature Matrix

| Dimension | GyID v2 | FIDO2/Passkeys | OAuth 2.0 + JWT | Biometrics (ISO 19794) |
|---|---|---|---|---|
| **Requires secret string** | ✘ | ✘ (hardware or biometric unlock) | ✓ (client secret) | ✘ |
| **Hardware required** | ✘ | ✓ (hardware key or hardware-bound platform) | ✘ | ✓ (biometric sensor) |
| **First-login friction** | Direct, no prior enrollment | Needs out-of-band pairing | Needs secret distribution | Needs enrollment + feature storage |
| **Anonymous/ephemeral identity** | ✓ (new username auto-enroll) | ✘ (explicit RP registration) | ✓ (with PKCE, delegated) | ✘ (biometric enrollment required) |
| **Device loss impact** | Clear localStorage; gone | Sync risk or structured recovery | Secret compromise → rotate | Irrevocable biometric signal |
| **AI password-guessing resistance** | ✓ No password to guess | ✓ No password to guess | ⚠️ Secret remains offline target | ✓ No password to guess |
| **SSH/CLI coverage** | ✓ Native :22 integration | ⚠️ Needs YubiKey | ✓ (delegated auth) | ✘ |
| **Missing factors non-blocking** | ✓ Core design | N/A (single authenticator binary) | N/A | ✘ (sensor failure = failure) |
| **Continuous confidence scoring** | ✓ (weighted sum) | N/A (authenticator success/fail) | N/A | ✘ |
| **Phishing resistance** | ⚠️ No domain binding | ✓ Domain-scoped credentials | ⚠️ Depends on flow | ✓ Template-bound |
| **Privacy (cross-RP tracking)** | ✓ No shared identifier | ⚠️ Hardware key may persist | ✓ No persistent identifier | ⚠️ Biometric re-identification risk |
| **Standardization** | Research prototype | W3C / FIDO Alliance | RFC 6749 / RFC 7519 | ISO/IEC 19794 |
| **Deployment complexity** | Low (HMAC + SQLite) | High (hardware + protocol stack) | Medium | High (sensor + template storage) |
| **Offline capability** | Server-key derivation (cannot verify offline) | Authenticator can verify user locally | Token bearer model | Sensor local match |

### 6.2 Design Space Positioning

GyID is not a **replacement** for FIDO2/Passkeys or OAuth 2.0. It occupies a complementary niche:

| When to use GyID | When to use FIDO2/Passkeys | When to use OAuth 2.0 |
|---|---|---|
| Daily low-friction login across SSH/Web/Mobile | High-value financial transactions requiring phishing resistance | Third-party delegation (login with X) |
| Anonymous users arriving without prior registration | Known users with hardware-capable devices | API access delegation |
| Ephemeral / temporary identity scenarios | Any scenario where a hardware authenticator is acceptable | Server-to-server or machine-to-machine auth |

A mature deployment can compose all three: GyID for the fast-lane daily login, FIDO2 for sensitive operations, OAuth for third-party integrations.

---

## 7 Production Implementation and Evaluation

### 7.1 Deployment

| Layer | Location | Runtime |
|---|---|---|
| HMAC core | `ssh/internal/gyid/gyid.go` | Shared library, Go, used by both SSH daemon and API |
| Factor store | `ssh/internal/store/store_gyid.go` | SQLite WAL mode, single process |
| API server | `ssh/cmd/api/main.go` | Go `:3002`, systemd unit `geoyuan-api` |
| SSH daemon | `ssh/main.go` | Go `:22`, systemd unit `geoyuan-ssh` |
| Browser client | `public/gyid-client.js` | Vanilla JS, 11.7 KB, zero dependencies |
| iOS SDK | `gyid-mobile/ios/` | Swift, Swift Package Manager |
| Android SDK | `gyid-mobile/android/` | Kotlin, minSdk 26, Gradle |

Production environment: Aliyun Singapore (ecs.g7, 2 vCPU / 8 GB), Nginx reverse proxy, `GEOYUAN_DATA_DIR=/opt/geoyuan-ssh/data` shared by both systemd services.

### 7.2 Test Suite and Results

| Phase | Coverage | Result |
|---|---|---|
| A · Baseline | `go test -race`, `go build`, `npm build` | All PASS |
| B · Cryptographic Core | Determinism, canonicalization, confidence grading, **cross-entry same-GyID guarantee** | All PASS (one P0 bug found and fixed as v2 — entry type was incorrectly included in HMAC input, causing identity fragmentation across channels) |
| C · API Contract | 32 test cases: init/complete/me plus boundary conditions and entry-type routing | 32 PASS / 0 FAIL |
| D · Security | JWT tampering, challenge replay, flood test, filesystem permissions, log leakage | 4 PASS / 2 WARN (username-impersonation exposure and username-whitelist gap identified — both by design, not by accident) |
| E · Cross-Entry | Real SSH-key login + Web curl simulation + identical factors → identical GyID | 11 PASS / 2 script false positives (manually verified PASS) |
| F · Browser | Static verification of `gyid-client.js` + API_BASE wiring | 17 PASS; interactive E2E blocked by browser automation environment — covered by Phase C/E protocol-level tests |
| H · Performance | Server-local benchmark | `gyid-init`: 8,206 QPS, p95 23 ms; `gyid-complete`: zero SQLite lock contention under realistic load |

### 7.3 Living Sample: Three Bindings for One User

Production database excerpt (user `samhuang`, user_id = 28):

```sql
sqlite> SELECT entry_type, substr(gyid,1,12), confidence, factor_count, last_seen
       FROM gyid_binding WHERE username='samhuang' ORDER BY last_seen;

entry   gyid(前12)  conf  factors  last_seen
────    ──────────  ────  ──────  ──────────────────────
ssh     8f2c63f87eb7 0.50      2  2026-12-08T01:11:57Z   ← SSH real-key login
web     2e388f476ff0 0.70      6  2026-12-08T01:11:47Z   ← Browser sim (curl)
web     341c2ee6c02b 0.40      4  2026-12-08T01:59:50Z   ← Real browser (browser_use)
```

Three bindings, three distinct GyIDs, one username, one user_id. The third binding (real browser, 4 factors, confidence 0.40) is below `ChallengeThreshold` — yet login **succeeded**. The browser_use virtual environment did not fully enable GPS, reducing factors from 6 → 4, confidence from 0.70 → 0.40 — but authentication never blocks. This is the factor-set-tolerance design promise, empirically validated on a production server.

---

## 8 Limitations and Roadmap

### 8.1 Challenge-Based Authentication

Currently, when `confidence < ChallengeThreshold`, the response includes `need_challenge=true` — but **no actual supplementary verification is triggered**. Planned challenge mechanisms:

- **Email OTP**: First time a new binding is observed for a user, send a 6-digit code to the user's registered email.
- **Existing-session confirmation**: Push a "Is this you?" dialog to an already-authenticated device belonging to the same username.
- **Second DeviceCheck factor**: Have the issuing device perform another `DCAppAttestGenerator` call and include the resulting attestation as supplementary evidence.

This closes the username-impersonation gap identified in §5.1.

### 8.2 JWT Blacklist

Introduce a Redis-backed JWT ID (`jti`) blacklist with 24-hour TTL. Device compromise → immediate token revocation instead of waiting for 1-hour expiry.

### 8.3 Real Device Mobile Testing

Migrate `gyid-mobile/` to Xcode and Android Studio to verify that real hardware produces valid `DeviceCheck`, `PlayIntegrity`, and `EXIF GPS` values, and to characterize the distribution of confidence scores across heterogeneous devices.

### 8.4 Server-Side Independent Factor Verification

Client-reported GPS can be cross-checked against server-observable signals:

| Client Claim | Server-Observable Cross-Check |
|---|---|
| `gps = -37.8123, 144.9678` (Melbourne) | IP geolocation via Cloudflare Radar / MaxMind GeoIP2 → nearby Melbourne → confidence boost |
| `bssid = AA:BB:CC:DD:EE:FF` | Public WiGLE community BSSID database → location consistency |
| `src_ip = 10.0.0.1` | Nginx `X-Forwarded-For` → confirmed same IP → confidence boost |

Server-observable signals are independent of client-reported values, providing an out-of-band integrity check.

### 8.5 Phishing Resistance Enhancement

GyID currently lacks domain binding (§5.7). Mitigation options:

1. **Origin factor as binding metadata** (not hash input). Record `Origin` header (browser) or hostname (SSH) alongside the binding. The server can flag "login from unexpected origin" as a risk indicator.
2. **FIDO2 credential as optional factor**. If configured, include the credential assertion as a high-weight (0.25) factor, implicitly inheriting FIDO2's domain binding. Fall back to GyID native path when no FIDO2 credential is registered.

### 8.6 Decentralized Master Key

Current key model: single file on one server disk (0600). Future: Shamir's Secret Sharing split into `k=2 of n=3` shares across three geographically independent servers. Startup requires any two shares to reconstruct the HMAC key. Single-server theft cannot recover the full key.

---

## References

[1] M. Gasser, "A Randomized Replacement Strategy for Password Protection," *Communications of the ACM*, vol. 22, no. 11, pp. 612–613, 1979.

[2] Zou et al., "Password Guessing Using Large Language Models," in *Proceedings of USENIX Security Symposium*, 2025.

[3] FEPGuesser: Feedback-Information Enhanced Password Guesser, in *IEEE Transactions on Information Forensics and Security*, 2025.

[4] ISACA, *Future-Proof Access: Overcoming Authentication Weaknesses With AI-Resistant Design*, 2026.

[5] Verizon Business, *2024 Data Breach Investigations Report*, 2024.

[6] NIST SP 800-63B-4, *Digital Identity Guidelines: Authentication*, U.S. National Institute of Standards and Technology, July 2025.

[7] FIDO Alliance, "Displace Password + OTP Authentication with Passkeys," white paper, 2024.

[8] ISO/IEC 9798-1:2010, *Information technology — Security techniques — Entity authentication — Part 1: General*.

[9] CONSEC, "Privacy-Enhancing Context Authentication from Location-Sensitive Data," *Sensors*, vol. 21, no. 4, 2021.

[10] PrivLocAuth, "Enabling Location-Aware Cross-Domain UAV Authentication with Zero-Knowledge Proofs," *Electronics*, vol. 14, no. 5, 2025.

[11] RIS-CLA, "Reviving Channel-State-Information-Based Continuous Location Authentication," in *Proceedings of IEEE S&P*, 2026.

---

## Appendix A · Canonicalization Specification

| Factor | Canonicalization Rule | Implementation |
|---|---|---|
| IPv4 address | Strip leading zeros from each octet; preserve IPv6 as-is | Manual string manipulation; avoid `net.ParseIP()` which may return nil for malformed-but-equivalent IPv4 representations |
| GPS latitude/longitude | String-truncate (floor) to 4 decimal places; do **not** apply `%04f` rounding | Direct string `[:4]` truncation of decimal component; rounding at 4 decimals can produce 1-meter boundary-jitter hash differences |
| SSH public-key fingerprint | Lowercase; colon-separated | Matches OpenSSH protocol output `sha256:aA:BB:cc:...` |
| Browser fingerprint | SHA-256 hex; lowercase | Composite: Canvas + WebGL + screen + UA + timezone, concatenated and hashed |
| `X-Forwarded-For` chain | Use first IP in chain (the originating client); strip any trailing proxy entries | Nginx configured to set `$http_x_forwarded_for = $remote_addr` (single-hop) |

**Why truncate, not round?** Rounding at the 4th decimal place creates ambiguity at ±50 cm boundaries — two physically identical GPS readings could round to different values. Floor/truncation is deterministic and provides 11-meter precision, sufficient for human-location recognition.

---

## Appendix B · License Statement

This whitepaper and all related materials (design documents, test plan, reference implementation, API specification, deployment scripts) are governed by a **dual-layer license** — complete terms at [LICENSE](./LICENSE) (same directory).

- **Non-commercial use**: Creative Commons Attribution-NonCommercial-NoDerivatives 4.0 International Public License. Free, requires attribution, prohibits commercial use and derivative works.
- **Commercial use**: **Requires a paid license fee and a signed written agreement with the author**, regardless of scale. Commercial use includes: integrating this technology into paid products, providing integration services for paying clients, using as formal basis for commercial decisions, or creating competing products. Commercial licenses do not grant free sub-licensing rights — derivative works still require payment when used commercially by third parties.

Application: contact the author through the project repository Issues or PRs.

In case of conflict between this appendix and the LICENSE file, the LICENSE file takes precedence.

**Copyright © 2026 Sam Huang, Geoyuan Project. All rights reserved.**

---

*GyID v2 · Geoyuan Identity · https://github.com/huanghe2026/diliy.cn*
