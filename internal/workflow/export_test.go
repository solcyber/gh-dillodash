package workflow

import "strings"

// MemberCached reports whether the session holds an approvers_team
// answer for me (a test waits on WarmMembership's read with it).
func MemberCached(team, me string) bool {
	memberMu.Lock()
	defer memberMu.Unlock()
	_, ok := memberCache[strings.ToLower(team+" "+me)]
	return ok
}
