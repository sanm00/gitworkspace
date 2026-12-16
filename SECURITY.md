# Security policy

请勿在公开 Issue、PR 或日志中披露漏洞细节。优先使用 [GitHub 私密漏洞报告](https://github.com/sanm00/gitworkspace/security/advisories/new)。若入口不可用，请通过[维护者主页](https://github.com/sanm00)提供的私下联系方式联系，或仅公开请求私下沟通渠道，不附任何漏洞细节。

## Report privately

Use [GitHub private vulnerability reporting](https://github.com/sanm00/gitworkspace/security/advisories/new)
if enabled. Otherwise use a private contact listed on the
[maintainer's profile](https://github.com/sanm00). If neither is available,
ask for a private reporting channel without disclosing the vulnerability.

Include the affected version or commit, Git version, operating system, impact,
preconditions and a minimal reproduction in a disposable repository. Describe
any unexpected writes to files, refs or the index. Remove credentials, private
paths, real source files and personal information. Please coordinate disclosure
with the maintainer before posting details publicly.

The rewrite is in development. Report the exact revision whenever possible.
There is no established support window or backport policy for earlier releases.

## Trust and data safety

- Run gws only in trusted repositories. Worktrees share Git configuration,
  refs and hooks. Git can execute hooks and filters even during a preview.
- Keep independent backups of important work. Avoid concurrent edits to the
  target during delivery. A gws lock cannot prevent another Git client from
  changing the repository.
- If publication is uncertain, preserve the affected worktrees and state.
  Inspect `git status`, the target history and `gws doctor` before retrying.
  Avoid forced removal and manual deletion of state during investigation.
- Review diagnostic output before sharing. Paths, branch names, commit messages
  and JSON fields can reveal private information.
