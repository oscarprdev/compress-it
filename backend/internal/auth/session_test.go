package auth

import "testing"

func TestSessionIsAdmin(t *testing.T) {
	cases := []struct {
		name    string
		session *Session
		want    bool
	}{
		{"admin", &Session{Role: "admin"}, true},
		{"another role", &Session{Role: "member"}, false},
		{"unknown role", &Session{Role: "owner"}, false},
		{"not a member yet", &Session{}, false},
		{"anonymous", nil, false},
	}
	for _, c := range cases {
		if got := c.session.IsAdmin(); got != c.want {
			t.Errorf("%s: IsAdmin = %v, want %v", c.name, got, c.want)
		}
	}
}
