---
name: gyid-test-plan
description: Run GyID tests covering Go unit tests, API contract checks, cross-entry identity consistency, browser E2E and security probes. Use when asked to test GyID or verify gyid auth endpoints.
---

# GyID 测试执行

按 `docs/gyid-test-plan.md` 执行，本文件是操作手册。repo 根目录指 `myweb/diliy.cn`。

## 前置检查

```bash
cd <repo>
git status --short          # 必须干净
git log --oneline -1        # 记录被测 commit
cd ssh && go version && cd ..
npm --version
```

服务健康（生产）：`ssh -p 2222 root@8.136.127.182 'systemctl is-active geoyuan-api geoyuan-ssh nginx'`

## Phase A — 回归基线

```bash
cd ssh
go build ./...
go test ./internal/gyid/... ./internal/store/... -race -count=1
cd ..
npm run build
ls -l dist/gyid-client.js
git diff --check
```

全部通过才继续。任何失败先记录为缺陷，不跳过。

## Phase B — 加密与规范化

在 `ssh/internal/gyid` 下补断言或临时跑 `go test -run TestCanonicalize -v`。必须覆盖：

- 因子顺序无关、GPS 截断到 4 位（非四舍五入）、IP 去前导零
- 换 username / 换 master key → GyID 必变
- **跨入口同共享因子 → GyID 必须相同**（决策 D-1）

若跨入口测试失败，检查 `canonicalizeInput()` 是否仍包含 `|e=<entry>`。包含即记为 P0-DEF-01，不要修改代码，先向用户报告。

## Phase C — API 契约（生产只读优先）

用唯一前缀避免污染：

```bash
BASE=https://diliy.cn
U=zz_test_c_$(date +%s)
INIT=$(curl -sk -X POST $BASE/api/v1/auth/gyid-init -H 'Content-Type: application/json' -d "{\"username\":\"$U\"}")
SESS=$(echo "$INIT" | python3 -c 'import sys,json;print(json.load(sys.stdin)["session_id"])')
CHAL=$(echo "$INIT" | python3 -c 'import sys,json;print(json.load(sys.stdin)["challenge"])')
curl -sk -X POST $BASE/api/v1/auth/gyid-complete -H 'Content-Type: application/json' \
  -d "{\"session_id\":\"$SESS\",\"challenge\":\"$CHAL\",\"username\":\"$U\",\"factors\":{\"browser_fp\":\"fp-$U\",\"device_uuid\":\"du-$U\"},\"entry_type\":\"web\"}"
```

逐项验证：正常 200、challenge 重放 401、过期 401、缺 `browser_fp` 拒绝、`/me` 无 token 401、合法 token 200 且 bindings 与 DB 一致、`entry_type` 未知值回落 web。

破坏性用例（洪水、注入、超长输入）只在本地 `localhost:3001` 跑。

## Phase D — 安全

```bash
# JWT 篡改：把签名最后一段替换后应 401
curl -sk -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer <tampered>" $BASE/api/v1/auth/me
```

同时检查：key 文件权限 `0600`、日志无明文 GyID/master key、`git push` 无 secret scanning 告警。

## Phase E — 跨入口一致性

- 同一 username 先从 SSH 登录、再 Web 登录，查 DB：

```bash
ssh -p 2222 root@8.136.127.182 \
  "sqlite3 -header -column /opt/geoyuan-ssh/data/geoyuan.db \
   \"SELECT username,user_id FROM gyid_registry WHERE username='<U>'; \
     SELECT username,entry_type,substr(gyid,1,12),confidence FROM gyid_binding WHERE username='<U>';\""
```

- 期望 registry 1 行、binding 按入口累加、`user_id` 相同。
- 同一设备重复 Web 登录：GyID 不变、binding 不增行。

## Phase F — 浏览器 E2E

若未安装 Playwright：`npm i -D @playwright/test && npx playwright install chromium`（用户已授权）。

用 Playwright 的 `context.grantPermissions(['geolocation'])` 与 `setGeolocation` 固定坐标，避免依赖真实定位。

必测：勾选/不勾选 GyID、拒绝定位、结果页回显、拦断 `gyid-client.js` 后降级、生产请求为同源 `/api/v1/...`、375×812 视口不溢出。

## Phase H — 性能（本地）

```bash
# 可选：k6 / hey / ab 任选其一
hey -z 60s -q 100 -m POST -H 'Content-Type: application/json' \
  -d '{"username":"zz_perf"}' http://localhost:3001/api/v1/auth/gyid-init
```

关注 p95、错误率、RSS 与 challenge 数量回落。

## Phase I — 运维与数据

- 停止 `geoyuan-ssh` 后 API 仍可登录
- 备份后恢复，`/me` 一致
- 表结构与代码 schema 逐字比对
- 部署二进制 `vcs.revision` 匹配 commit 且 `vcs.modified=false`

## 必须清理

```bash
ssh -p 2222 root@8.136.127.182 "sqlite3 /opt/geoyuan-ssh/data/geoyuan.db \
  \"PRAGMA foreign_keys=ON;BEGIN; \
   DELETE FROM gyid_binding WHERE username LIKE 'zz_test_%'; \
   DELETE FROM gyid_registry WHERE username LIKE 'zz_test_%'; \
   DELETE FROM users WHERE username LIKE 'zz_test_%';COMMIT;\""
```

随后校验基线（当前应为 1/1/1）与 `PRAGMA integrity_check`。

## 报告格式

每个 Phase 输出：用例 ID、命令、实际结果、通过/失败、证据（输出片段或 DB 查询结果）。失败项写入缺陷清单：ID、复现步骤、期望、实际、优先级。

## 停止条件

- 出现 P0 缺陷（尤其 P0-DEF-01 跨入口 ID 不一致）时，停止后续阶段，先报告
- 生产 DB 计数偏离基线时，停止并先恢复数据
- 任何阶段需要修改生产代码或重启生产服务，先征求用户确认
