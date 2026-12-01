package handlers

import (
	"strings"
	"testing"
	"time"

	"loanscore/backend/internal/store"
)

func TestParseStaffNumber(t *testing.T) {
	good := map[string]int64{"1001": 1001, " 1001 ": 1001, "STF-1001": 1001, "stf-1001": 1001, "STF 1001": 1001, "STF1001": 1001, "STF–1001": 1001}
	for in, want := range good {
		if n, ok := parseStaffNumber(in); !ok || n != want {
			t.Errorf("parseStaffNumber(%q) = %d, %v; want %d, true", in, n, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "STF-", "0", "-5", "10.5", "1001; DROP TABLE users", "99999999999999999999"} {
		if n, ok := parseStaffNumber(in); ok {
			t.Errorf("parseStaffNumber(%q) = %d, true; want it rejected", in, n)
		}
	}
}

func TestStaffRef(t *testing.T) {
	if got := staffRef(1001); got != "STF-1001" {
		t.Errorf("staffRef = %q", got)
	}
}

func TestLimiterBlocksThenExpires(t *testing.T) {
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	l := newLimiter(3, 15*time.Minute)
	l.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		l.fail("a")
	}
	if l.blocked("a") {
		t.Fatal("blocked after 2 of 3 failures")
	}
	l.fail("a")
	if !l.blocked("a") {
		t.Fatal("not blocked after 3 failures")
	}
	if l.blocked("b") {
		t.Fatal("one key's failures blocked another key")
	}
	now = now.Add(16 * time.Minute)
	if l.blocked("a") {
		t.Fatal("still blocked after the window passed")
	}
	if len(l.hits) != 0 {
		t.Errorf("expired entries were not cleaned up: %v", l.hits)
	}
	l.fail("a")
	l.reset("a")
	if l.blocked("a") || len(l.hits) != 0 {
		t.Error("reset did not clear the key")
	}
}

func TestIsStaff(t *testing.T) {
	t.Setenv("ADMIN_EMAILS", "boss@example.com")
	s := New(Deps{})
	cases := []struct {
		name string
		u    *store.User
		want bool
	}{
		{"nobody", nil, false},
		{"customer", &store.User{Email: "c@example.com"}, false},
		{"staff number, signed in with it", &store.User{Email: "s@example.com", StaffNumber: 1001, StaffSession: true}, true},
		{"staff number, but signed in on the customer page", &store.User{Email: "s@example.com", StaffNumber: 1001}, false},
		{"customer whose email is in the old ADMIN_EMAILS setting", &store.User{Email: "boss@example.com"}, false},
		{"a customer can't claim staff by session flag alone", &store.User{Email: "c@example.com", StaffSession: true}, false},
	}
	for _, c := range cases {
		if got := s.isStaff(c.u); got != c.want {
			t.Errorf("%s: isStaff = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStaffPages(t *testing.T) {
	login := render(t, "admin_login", map[string]any{"Error": "Staff number or password is incorrect.", "StaffNumber": "STF-1001"})
	for _, want := range []string{"Staff sign in", `name="staff_number"`, `action="/admin/login"`, "incorrect", `value="STF-1001"`, "/admin/register"} {
		if !strings.Contains(login, want) {
			t.Errorf("login page is missing %q", want)
		}
	}

	form := render(t, "admin_register", map[string]any{"Name": "Grace", "Email": "g@example.com"})
	for _, want := range []string{`action="/admin/register"`, `name="registration_code"`, `type="password"`, `value="Grace"`} {
		if !strings.Contains(form, want) {
			t.Errorf("register form is missing %q", want)
		}
	}

	closed := render(t, "admin_register", map[string]any{"Closed": true})
	if !strings.Contains(closed, "registration is closed") || strings.Contains(closed, `name="registration_code"`) {
		t.Error("closed registration should say so and not offer the form")
	}

	done := render(t, "admin_register", map[string]any{"Registered": true, "Name": "Grace", "StaffNumber": "STF-1001"})
	for _, want := range []string{"STF-1001", "registered", `href="/admin/login"`} {
		if !strings.Contains(done, want) {
			t.Errorf("registered page is missing %q", want)
		}
	}
}

func TestAdminLoanPageShowsWhoDecided(t *testing.T) {
	l := testLoan()
	at := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	l.Status, l.DecidedAt, l.DecidedByName, l.DecidedByStaffNum = "approved", &at, "Wanjiru K", 1002
	out := render(t, "admin_loan", map[string]any{"Loan": l, "Review": buildReview(l, nil, nil)})
	if !strings.Contains(out, "Approved by") || !strings.Contains(out, "Wanjiru K (STF-1002)") {
		t.Error("the approving staff member should be shown on the loan")
	}
	l.Status = "rejected"
	out = render(t, "admin_loan", map[string]any{"Loan": l, "Review": buildReview(l, nil, nil)})
	if !strings.Contains(out, "Rejected by") {
		t.Error("a rejected loan should say who rejected it")
	}
}

func TestStaffNavShowsWhoIsSignedIn(t *testing.T) {
	l := testLoan()
	out := render(t, "admin_loan", map[string]any{
		"Loan": l, "Review": buildReview(l, nil, nil),
		"User": &store.User{FullName: "Wanjiru K", Email: "w@example.com", StaffNumber: 1002, StaffSession: true},
	})
	if !strings.Contains(out, "Wanjiru K") || !strings.Contains(out, "STF-1002") {
		t.Error("staff nav should show the signed-in name and staff number")
	}
	if strings.Contains(out, "My details") {
		t.Error("staff pages should not show the customer menu")
	}
}
