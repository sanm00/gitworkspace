package gitworkspace

import "strings"

// rev-parse can resolve a differently cased loose ref on macOS. Only a name
// advertised verbatim by Git can participate in ownership checks or updates.
func (c checkout) direct(branch string) (string, error) {
	ref := "refs/heads/" + branch
	if branch == "" || strings.HasPrefix(branch, "-") || c.do("check-ref-format", ref) != nil {
		return "", problem("target_ref_invalid", "invalid branch %q", branch)
	}
	rows, err := c.git("for-each-ref", "--format=%(refname)%09%(objectname)%09%(objecttype)%09%(symref)", "refs/heads/")
	if err != nil {
		return "", err
	}
	var oid string
	for line := range strings.SplitSeq(rows, "\n") {
		f := strings.Split(line, "\t")
		if !strings.EqualFold(f[0], ref) {
			continue
		}
		if len(f) != 4 || f[0] != ref || oid != "" || !oidPattern.MatchString(f[1]) || f[2] != "commit" || f[3] != "" {
			return "", problem("target_ref_invalid", "expected a unique direct local branch with exact spelling %q", branch)
		}
		oid = f[1]
	}
	if oid == "" {
		return "", problem("target_ref_invalid", "local branch %q does not exist", branch)
	}
	return oid, nil
}
