package browse

import "fmt"

// Scope confines some leaves to content scopes (spec 024, 034): a component
// of leaf IDs[i] shows only when one of its assets' paths matches Res[i], a
// file only when its own path does. Leaves not listed show everything. The
// zero value confines nothing.
type Scope struct {
	IDs []int64
	Res []string
}

// args are the two query arguments the conditions below refer to.
func (s Scope) args() []any {
	ids, res := s.IDs, s.Res
	if ids == nil {
		ids, res = []int64{}, []string{}
	}
	return []any{ids, res}
}

// Args are the scope's arguments for the conditions of Visible.
func (s Scope) Args() []any { return s.args() }

// Visible is the condition that component alias c is in scope, with the
// scope arguments at $n and $n+1.
func Visible(c string, n int) string {
	return fmt.Sprintf(`(NOT %[1]s.repo_id = ANY($%[2]d) OR EXISTS (SELECT 1 FROM asset sa
		JOIN unnest($%[2]d::bigint[], $%[3]d::text[]) s(r, re) ON s.r = sa.repo_id
		WHERE sa.component_id = %[1]s.id AND sa.path ~ s.re))`, c, n, n+1)
}

// fileVisible is the condition that asset alias a is in scope.
func fileVisible(a string, n int) string {
	return fmt.Sprintf(`(NOT %[1]s.repo_id = ANY($%[2]d) OR EXISTS (SELECT 1
		FROM unnest($%[2]d::bigint[], $%[3]d::text[]) s(r, re) WHERE s.r = %[1]s.repo_id AND %[1]s.path ~ s.re))`, a, n, n+1)
}
