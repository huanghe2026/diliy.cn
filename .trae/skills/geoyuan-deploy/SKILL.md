---
name: geoyuan-deploy
description: Safely commit, build, deploy, verify, and roll back Geoyuan services. Use for 提交并部署, 发布, 上线, redeploy, or rollback requests. Do not use for code-only edits.
---

# Geoyuan Deploy

将已验证的代码发布到生产。默认只发布用户明确指定的服务；未指定时，根据本次改动判断并说明范围。不要顺带重启 `geoyuan-api`、Nginx 或 Web 服务。

## 授权与边界

- “提交并部署”表示授权提交当前相关改动并部署指定服务；仍须列出实际提交的文件和重启的服务。
- 如果用户只说“好的”“执行吧”，且上一轮没有明确列出目标环境、变更范围和重启影响，先用一句话确认，不要直接发布。
- 未经明确要求，不 push、不合并 `main`、不创建 tag、不修改 Git 身份、不提交无关文件。
- 不把服务器密码、私钥、RPC key、钱包 seed、LLM key 或 `.env` 内容写入技能、提交、日志或回复。
- 检查 systemd 时优先使用 `systemctl show` 的指定属性。`systemctl cat` 可能输出 `Environment=` 中的密钥；必须查看时先脱敏，不要把原始内容贴入对话或报告。
- 遇到工作区脏、多个 worktree、分支不明或改动范围不清时，先展示 `git status --short`，只暂存与本次发布相关的明确路径，禁止 `git add -A`。
- 如果当前分支是 `main` 且需要修复，先确认直接修改还是独立 worktree；用户已经选择过时不重复询问。

## 1. 发布前检查 CI 并发

`.github/workflows/deploy-go.yml` 当前会在任意 `ssh/**` 推送到任意分支后，交叉编译并**同时安装、重启 SSH 和 API**，且没有 `concurrency` 限制。

手动发布前必须检查是否有同工作流运行中或排队：

```bash
cd /home/huanghe/myweb/diliy.cn
gh run list --workflow=deploy-go.yml --status in_progress --limit 10
gh run list --workflow=deploy-go.yml --status queued --limit 10
```

- 如果存在运行，先等待其结束或暂停手动发布；不要与 CI 交替替换同一二进制。
- 如果刚 push 过，先找到本次 run 并监视结果：

```bash
gh run list --workflow=deploy-go.yml --branch main --limit 3
RUN_ID=REPLACE_WITH_RUN_ID
gh run watch "$RUN_ID" --exit-status
```

执行前把 `REPLACE_WITH_RUN_ID` 替换为真实 run id。检查后到部署完成前不要 push 或触发其他发布；在远端执行 `stop` 前再查一次是否有新运行，若出现则暂停手动部署。

- CI 已成功部署同一 revision 时，不重复手动替换；执行健康验证，并在报告中注明 **API 也被 CI 重启**。
- 只发布 SSH 时，不要通过 push 触发当前 workflow 后再手动部署。若需要“只发布一个服务”或串行化部署，应单独修改 workflow，增加 `workflow_dispatch` 服务选择和 `concurrency`；本技能不假装该能力已经存在。

## 2. 提交前验证

本地 Git / Go 命令以仓库根目录 `/home/huanghe/myweb/diliy.cn` 为基准。每次新的 shell 调用先执行 `cd /home/huanghe/myweb/diliy.cn`，不要假设上一次调用的 cwd 或变量仍然保留。

1. 检查范围、最近提交风格和作者身份：

```bash
cd /home/huanghe/myweb/diliy.cn
git status --short
git diff --stat
git diff --check
git log --oneline -10
git var GIT_AUTHOR_IDENT
```

2. 阅读本次 diff，确认没有密钥、调试输出、无关格式化和未接线的新符号。只发布相关改动。
3. SSH/Go 后端至少运行：

```bash
cd ssh
go vet ./...
go test -count=1 ./...
```

涉及其他模块时增加对应测试或构建。测试失败则停止发布并报告，不能跳过。

4. 使用仓库现有提交风格。当前常见格式为 `fix(store): ...`、`feat(tui): ...`。只暂存明确列出的文件，然后提交：

```bash
git add -- path1 path2
git commit -m "<type>(<scope>): <subject>"
git status --short
git log -1 --oneline
```

如果用户只要求部署而不要求提交，先确认是否部署工作区构建。包含未提交源码改动或 `vcs.modified=true` 的二进制不能声称精确对应某个 SHA，必须明确提示实际 revision 与工作区状态。

## 3. 构建与发布前探查

SSH 服务的已知生产入口：

| 项 | 值 |
|---|---|
| SSH 运维入口 | `root@8.136.127.182`，端口 `2222` |
| systemd unit | `geoyuan-ssh` |
| 安装目录 | `/opt/geoyuan-ssh` |
| 二进制 | `/opt/geoyuan-ssh/geoyuan-ssh` |
| 备份目录 | `/opt/geoyuan-ssh/backups` |
| 运行用户/组 | `geoyuan:geoyuan` |
| 数据目录 | `/opt/geoyuan-ssh/data` |
| 服务端口 | `:22` |

这些是项目运维路径，不是凭据。若探查结果不同，以实际 systemd 配置为准并向用户说明。

1. 从 `ssh/` 构建 Linux amd64 静态二进制：

```bash
cd "$(git rev-parse --show-toplevel)/ssh"
SSH_DIRTY=$(git status --porcelain --untracked-files=all -- .)
if [ -n "$SSH_DIRTY" ]; then
  printf '%s\n' "$SSH_DIRTY"
  echo "ssh/ has uncommitted or untracked source files; commit or explicitly approve a dirty build" >&2
  exit 1
fi
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" \
  -o /tmp/geoyuan-ssh-deploy .
REVISION=$(git rev-parse HEAD)
LOCAL_MD5=$(md5sum /tmp/geoyuan-ssh-deploy | awk '{print $1}')
VCS_REV=$(go version -m /tmp/geoyuan-ssh-deploy | sed -n 's/^[[:space:]]*build[[:space:]]*vcs.revision=//p' | head -n1)
VCS_MOD=$(go version -m /tmp/geoyuan-ssh-deploy | sed -n 's/^[[:space:]]*build[[:space:]]*vcs.modified=//p' | head -n1)
echo "revision=$REVISION vcs_rev=$VCS_REV vcs_modified=$VCS_MOD md5=$LOCAL_MD5"
test "$VCS_REV" = "$REVISION"
if [ "$VCS_MOD" = "true" ]; then
  echo "vcs.modified=true; inspect paths outside ssh/ before attributing the build to HEAD"
  git status --short
fi
```

已验证该静态构建可成功编译，且 `-trimpath -ldflags="-s -w"` 不会移除 VCS revision 信息。`vcs.revision` 必须等于 `REVISION`。

**不要把 `vcs.modified=false` 作为硬性前提**：仓库中 `ssh/` 之外的未跟踪文件（例如技能文档）也可能使 Go 标记为 modified。硬性边界是 `ssh/` 目录无未提交 / 未跟踪源码改动；若 `vcs.modified=true`，检查 `git status --short`，确认差异仅在本次服务源码之外并写入报告。若 `ssh/` 本身 dirty，必须停止，除非用户明确批准部署未提交的工作区构建；此时不得声称二进制精确对应 HEAD。

每条 Shell 调用通常是新进程；后续命令需重新计算 `REVISION` 和 `LOCAL_MD5`，或在同一次调用中串联完整发布流程。

2. 检查线上状态、路径、磁盘和当前源码 revision：

```bash
ssh -p 2222 root@8.136.127.182 '
  systemctl is-active geoyuan-ssh
  systemctl show geoyuan-ssh -p MainPID -p User -p Group -p WorkingDirectory -p ExecStart -p NRestarts --no-pager
  ls -l /opt/geoyuan-ssh/geoyuan-ssh
  df -h /opt
  go version -m /opt/geoyuan-ssh/geoyuan-ssh 2>/dev/null | grep vcs.revision || true
'
```

读取旧 revision 后，列出它到新提交之间将一并发布的变更：

```bash
OLD_REV=$(ssh -p 2222 root@8.136.127.182 \
  "go version -m /opt/geoyuan-ssh/geoyuan-ssh | sed -n 's/^[[:space:]]*build[[:space:]]*vcs.revision=//p' | head -n1")
test -n "$OLD_REV"
git log --oneline "$OLD_REV..$REVISION"
```

若旧 revision 不是新提交的祖先、历史无法在本地找到，或列表包含用户未预期的提交，暂停并确认发布范围。

当前服务器的 `net.ipv4.ip_unprivileged_port_start=0`，进程无需 capabilities 即可绑定 `:22`，**不要机械执行 `setcap`**。只有实际出现 `permission denied` 且 sysctl 已变化时，再检查绑定策略和 systemd 配置。

3. 上传到临时路径并强制核对 md5：

```bash
LOCAL_MD5=$(md5sum /tmp/geoyuan-ssh-deploy | awk '{print $1}')
scp -P 2222 /tmp/geoyuan-ssh-deploy \
  root@8.136.127.182:/tmp/geoyuan-ssh-deploy.new
REMOTE_UPLOAD_MD5=$(ssh -p 2222 root@8.136.127.182 \
  "md5sum /tmp/geoyuan-ssh-deploy.new | awk '{print \$1}'")
test "$REMOTE_UPLOAD_MD5" = "$LOCAL_MD5"
```

md5 不一致时停止，不替换线上二进制，并删除或重新上传不可信的临时文件。

## 4. 备份、替换、断言与自动回滚

以下脚本在远端一次执行。它会：

- 要求旧服务原本 active，并记录旧 PID；
- 备份后比较 md5，确认备份完整；
- 在 `stop → install → start → 健康断言` 任一步失败时自动恢复备份；
- 断言 active、PID 已变化、banner 正确、进程和重启计数连续稳定；
- 成功后输出本次备份路径，并只保留最近 5 份备份。

仅适用于**没有不可逆数据库迁移**的发布。若包含不可逆迁移，不要使用自动恢复，先制定独立的数据库兼容与回滚方案。

```bash
ssh -p 2222 root@8.136.127.182 'bash -s' <<'REMOTE'
set -Eeuo pipefail

UNIT=geoyuan-ssh
APP=/opt/geoyuan-ssh/geoyuan-ssh
NEW=/tmp/geoyuan-ssh-deploy.new
BACKUP_DIR=/opt/geoyuan-ssh/backups
TS="$(date +%s)-$$"
BACKUP="$BACKUP_DIR/geoyuan-ssh.bak.$TS"

banner_ok() {
  local banner
  banner=$(timeout 5 bash -c 'exec 3<>/dev/tcp/127.0.0.1/22; IFS= read -r line <&3; printf "%s" "$line"' 2>/dev/null | tr -d '\r') || return 1
  [ "$banner" = "SSH-2.0-Go" ]
}

systemctl is-active --quiet "$UNIT" || {
  echo "PRECHECK_FAILED: $UNIT is not active before deploy" >&2
  exit 1
}
test -s "$NEW"
mkdir -p "$BACKUP_DIR"

OLD_PID=$(systemctl show "$UNIT" -p MainPID --value)
test "$OLD_PID" != "0"
OLD_MD5=$(md5sum "$APP" | awk '{print $1}')
cp -a "$APP" "$BACKUP"
BACKUP_MD5=$(md5sum "$BACKUP" | awk '{print $1}')
test "$BACKUP_MD5" = "$OLD_MD5"
echo "Backup: $BACKUP md5=$BACKUP_MD5 old_pid=$OLD_PID"

rollback() {
  local rc=$?
  trap - ERR
  echo "DEPLOY_FAILED rc=$rc; rolling back to $BACKUP" >&2
  systemctl stop "$UNIT" 2>/dev/null || true
  if install -o geoyuan -g geoyuan -m 0755 "$BACKUP" "$APP" \
    && systemctl restart "$UNIT"; then
    sleep 3
    if systemctl is-active --quiet "$UNIT" && banner_ok; then
      echo "ROLLBACK_OK active and banner healthy" >&2
    else
      echo "ROLLBACK_STARTED_BUT_UNHEALTHY; inspect immediately" >&2
    fi
  else
    echo "ROLLBACK_FAILED; manual recovery required with $BACKUP" >&2
  fi
  exit "$rc"
}
trap rollback ERR

START_EPOCH=$(date +%s)
NEW_MD5=$(md5sum "$NEW" | awk '{print $1}')
systemctl stop "$UNIT"
install -o geoyuan -g geoyuan -m 0755 "$NEW" "$APP"
INSTALLED_MD5=$(md5sum "$APP" | awk '{print $1}')
test "$INSTALLED_MD5" = "$NEW_MD5"
systemctl reset-failed "$UNIT" 2>/dev/null || true
systemctl start "$UNIT"

NEW_PID=0
for _ in $(seq 1 15); do
  sleep 2
  if systemctl is-active --quiet "$UNIT"; then
    CANDIDATE_PID=$(systemctl show "$UNIT" -p MainPID --value)
    if [ "$CANDIDATE_PID" != "0" ] && [ "$CANDIDATE_PID" != "$OLD_PID" ] && banner_ok; then
      NEW_PID=$CANDIDATE_PID
      break
    fi
  fi
done

systemctl is-active --quiet "$UNIT"
NEW_PID=$(systemctl show "$UNIT" -p MainPID --value)
test "$NEW_PID" != "0"
test "$NEW_PID" != "$OLD_PID"
banner_ok

sleep 5
STABLE_PID=$(systemctl show "$UNIT" -p MainPID --value)
STABLE_RESTARTS=$(systemctl show "$UNIT" -p NRestarts --value)
sleep 5
test "$(systemctl show "$UNIT" -p MainPID --value)" = "$STABLE_PID"
test "$(systemctl show "$UNIT" -p NRestarts --value)" = "$STABLE_RESTARTS"
test "$STABLE_PID" = "$NEW_PID"

echo "DEPLOY_OK pid=$NEW_PID NRestarts=$STABLE_RESTARTS md5=$(md5sum "$APP" | awk '{print $1}')"

trap - ERR
set +e
journalctl -u "$UNIT" --no-pager --since "@$START_EPOCH" -n 80
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'geoyuan-ssh.bak.*' \
  -printf '%T@ %p\n' | sort -nr | tail -n +6 | cut -d' ' -f2- \
  | xargs -r -d '\n' rm --
true
REMOTE
```

注意：`find ... -printf` 的时间戳与路径之间含空格，但当前备份路径无空格，`cut -d' ' -f2-` 可正确保留路径。不要把该清理规则扩展到其他文件或其他目录。

不要一上来 `kill -9`。只有服务停止异常且已经查看状态和日志时，才诊断并处理进程。

## 5. 部署后的独立一致性与健康复核

即使远端脚本输出成功，也要从本地再次断言 md5 和 revision：

```bash
cd /home/huanghe/myweb/diliy.cn
REVISION=$(git rev-parse HEAD)
LOCAL_MD5=$(md5sum /tmp/geoyuan-ssh-deploy | awk '{print $1}')
REMOTE_MD5=$(ssh -p 2222 root@8.136.127.182 \
  "md5sum /opt/geoyuan-ssh/geoyuan-ssh | awk '{print \$1}'")
test "$REMOTE_MD5" = "$LOCAL_MD5"

REMOTE_REV=$(ssh -p 2222 root@8.136.127.182 \
  "go version -m /opt/geoyuan-ssh/geoyuan-ssh | sed -n 's/^[[:space:]]*build[[:space:]]*vcs.revision=//p' | head -n1")
test "$REMOTE_REV" = "$REVISION"
echo "verified revision=$REMOTE_REV md5=$REMOTE_MD5"
```

再读取服务状态和近期日志：

```bash
ssh -p 2222 root@8.136.127.182 '
  systemctl is-active geoyuan-ssh
  systemctl show geoyuan-ssh -p MainPID -p NRestarts --no-pager
  journalctl -u geoyuan-ssh --no-pager -n 40 --since "2 minutes ago"
  timeout 5 bash -c "exec 3<>/dev/tcp/127.0.0.1/22; head -n 1 <&3"
'
```

通过标准：

- `active`，PID 稳定，`NRestarts` 在连续观察期内不增长。
- `:22` 正常监听，SSH banner 为 `SSH-2.0-Go`。
- 日志没有新的 panic、fatal、数据库表不存在或持续初始化失败。
- 本地、上传临时文件和安装后的远端二进制 md5 一致。
- 远端 `vcs.revision` 与提交一致，且 `ssh/` 构建目录洁净；若 `vcs.modified=true`，差异必须已经查明并记录，不能简单声称整个仓库完全洁净。

涉及数据库修复时，只做只读 schema / `EXPLAIN` 验证；不要在生产执行真实 `DELETE` 来“测试”。涉及资产、钱包或合约的改动，还要检查对应初始化日志，不发送真实交易。

**TUI 专项**：banner 和端口正常不能证明界面正常。涉及 header、LOGO、鼠标、菜单或 resize 时，继续执行 `geoyuan-tui-header` 与 `tui-header-responsive` 中的帧高、行宽和 PTY / 真实会话验证。旧 SSH 会话需退出重连。

## 6. 手动回滚

若自动回滚未执行、回滚后仍不健康，或当时禁用了自动回滚，先确认备份路径，再执行：

```bash
BACKUP=/opt/geoyuan-ssh/backups/REPLACE_WITH_BACKUP_FILENAME
ssh -p 2222 root@8.136.127.182 "set -Eeuo pipefail
systemctl stop geoyuan-ssh 2>/dev/null || true
install -o geoyuan -g geoyuan -m 0755 '$BACKUP' /opt/geoyuan-ssh/geoyuan-ssh
systemctl reset-failed geoyuan-ssh 2>/dev/null || true
systemctl restart geoyuan-ssh
sleep 3
systemctl is-active geoyuan-ssh
"
```

执行前把 `REPLACE_WITH_BACKUP_FILENAME` 替换为实际备份文件名。回滚后再次检查日志、PID、稳定性、banner 和 md5，并报告失败现象、备份路径及回滚结果。

若包含数据库迁移，不要自动恢复或删除数据库；先确认迁移兼容性并单独制定回滚方案。

## 7. 完成报告

简明列出：

- 提交 SHA、commit message 和分支 / worktree。
- 测试命令及结果。
- 实际部署的服务、源码 revision、`vcs.modified` 和 md5。
- `active`、PID、`NRestarts`、SSH banner、关键日志等验证结果。
- 备份绝对路径、备份保留策略及是否发生回滚。
- CI 是否运行、是否连带重启 API。
- 未执行的事项，例如“未 push、未合并 main、未重启 API”。

## 其他服务

`geoyuan-api`、Astro Web 或后续新增服务不能照搬 SSH 的路径和端口。先从 `.github/workflows/`、systemd 配置和项目文档确认实际构建命令、安装目录、运行用户及健康检查，再按同样的“CI 并发确认 → 范围确认 → 测试 → 备份 → 发布 → 显式健康断言 → 可回滚”流程执行。
