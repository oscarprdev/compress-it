package auth

import "testing"

func TestSessionCan(t *testing.T) {
	cases := []struct {
		name    string
		session *Session
		want    bool
	}{
		{"admin has everything", &Session{Role: "admin", Permissions: []string{"*"}}, true},
		{"explicit permission", &Session{Role: "member", Permissions: []string{PermStore}}, true},
		{"demo has none", &Session{Role: "demo", Permissions: []string{}}, false},
		{"other permission only", &Session{Permissions: []string{"files:compress"}}, false},
		{"not a member yet", &Session{}, false},
		{"open server", &Session{Name: "anyone"}, false},
		{"no session", nil, false},
	}
	for _, c := range cases {
		if got := c.session.Can(PermStore); got != c.want {
			t.Errorf("%s: Can = %v, want %v", c.name, got, c.want)
		}
	}
}
