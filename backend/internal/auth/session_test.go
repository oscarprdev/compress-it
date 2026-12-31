package auth

import "testing"

func TestSessionIsAdmin(t *testing.T) {
	cases := []struct {
		name    string
		session *Session
		want    bool
	}{
		{"admin", &Session{Role: "admin", Permissions: []string{"*"}}, true},
		{"admin role without permissions", &Session{Role: "admin"}, true},
		{"every permission but another role", &Session{Role: "member", Permissions: []string{"*"}}, false},
		{"member", &Session{Role: "member", Permissions: []string{"bucket:store"}}, false},
		{"not a member yet", &Session{}, false},
		{"anonymous", nil, false},
	}
	for _, c := range cases {
		if got := c.session.IsAdmin(); got != c.want {
			t.Errorf("%s: IsAdmin = %v, want %v", c.name, got, c.want)
		}
	}
}
