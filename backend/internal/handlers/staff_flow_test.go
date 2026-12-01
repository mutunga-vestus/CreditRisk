package handlers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"loanscore/backend/internal/mailer"
	"loanscore/backend/internal/store"
)

const testRegCode = "letmein-4821"

type harness struct {
	t   *testing.T
	h   http.Handler
	st  *store.Store
	ctx context.Context
}

func newHarness(t *testing.T, code string) *harness {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the staff sign-in tests against Postgres")
	}
	ctx := context.Background()
	st, err := store.New(ctx, dsn)
	if err != nil {
		t.Fatalf("database: %v", err)
	}
	t.Cleanup(st.DB.Close)
	srv := New(Deps{Store: st, Mail: &mailer.Mailer{}, AdminRegistrationCode: code, BaseURL: "http://test"})
	return &harness{t: t, h: srv.Routes(), st: st, ctx: ctx}
}

func (h *harness) do(method, path string, form url.Values, c *http.Cookie) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func cookieFrom(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName && c.Value != "" {
			return c
		}
	}
	return nil
}

func uniqueEmail() string { return fmt.Sprintf("t%d@example.test", time.Now().UnixNano()) }

var staffNumberRE = regexp.MustCompile(`STF-(\d+)`)

type staffAcct struct {
	Email, Password, Ref string
	Number               int64
}

func (h *harness) registerStaff(name string) staffAcct {
	h.t.Helper()
	a := staffAcct{Email: uniqueEmail(), Password: "correct horse"}
	rec := h.do("POST", "/admin/register", url.Values{"full_name": {name}, "email": {a.Email}, "password": {a.Password}, "registration_code": {testRegCode}}, nil)
	m := staffNumberRE.FindStringSubmatch(rec.Body.String())
	if rec.Code != 200 || m == nil {
		h.t.Fatalf("register staff: status %d, body has no staff number", rec.Code)
	}
	a.Ref = m[0]
	a.Number, _ = strconv.ParseInt(m[1], 10, 64)
	return a
}

func (h *harness) staffLogin(a staffAcct, number string) *httptest.ResponseRecorder {
	return h.do("POST", "/admin/login", url.Values{"staff_number": {number}, "password": {a.Password}}, nil)
}

func (h *harness) customer() (id int64, session *http.Cookie) {
	h.t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("customer pass"), bcrypt.MinCost)
	id, err := h.st.CreateUser(h.ctx, uniqueEmail(), "Customer One", string(hash))
	if err != nil {
		h.t.Fatal(err)
	}
	tok, err := h.st.CreateSession(h.ctx, id, time.Hour)
	if err != nil {
		h.t.Fatal(err)
	}
	return id, &http.Cookie{Name: cookieName, Value: tok}
}

func (h *harness) pendingLoan(uid int64) int64 {
	h.t.Helper()
	if err := h.st.SaveAssessment(h.ctx, uid, store.Assessment{Approved: true, AmountKES: 50000, Probability: 0.9}); err != nil {
		h.t.Fatal(err)
	}
	a, err := h.st.LatestAssessment(h.ctx, uid)
	if err != nil {
		h.t.Fatal(err)
	}
	id, err := h.st.CreateLoanApplication(h.ctx, uid, a.ID, 50000, store.LoanTerms{AnnualRatePct: 14, Months: 6, MonthlyInstallmentKES: 9000, TotalRepayableKES: 54000})
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *harness) loan(id int64) *store.AdminLoan {
	h.t.Helper()
	l, err := h.st.AdminLoanByID(h.ctx, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return l
}

func TestStaffRegistrationNeedsTheCode(t *testing.T) {
	h := newHarness(t, testRegCode)
	email := uniqueEmail()
	form := func(code string) url.Values {
		return url.Values{"full_name": {"Eve"}, "email": {email}, "password": {"password123"}, "registration_code": {code}}
	}
	if rec := h.do("POST", "/admin/register", form("wrong"), nil); rec.Code != http.StatusForbidden {
		t.Errorf("wrong code: status %d, want 403", rec.Code)
	}
	if _, err := h.st.UserByEmail(h.ctx, email); err == nil {
		t.Fatal("an account was created with the wrong registration code")
	}
	rec := h.do("POST", "/admin/register", form(testRegCode), nil)
	if rec.Code != 200 || !staffNumberRE.MatchString(rec.Body.String()) {
		t.Fatalf("right code: status %d, no staff number shown", rec.Code)
	}
	u, err := h.st.UserByEmail(h.ctx, email)
	if err != nil || u.StaffNumber == 0 {
		t.Fatalf("staff account not saved with a number: %+v %v", u, err)
	}
	if strings.Contains(u.PasswordHash, "password123") {
		t.Error("password stored in the clear")
	}
	if rec := h.do("POST", "/admin/register", form(testRegCode), nil); rec.Code != http.StatusConflict {
		t.Errorf("same email twice: status %d, want 409", rec.Code)
	}
}

func TestEachStaffMemberGetsTheirOwnNumber(t *testing.T) {
	h := newHarness(t, testRegCode)
	a, b := h.registerStaff("Ann"), h.registerStaff("Ben")
	if a.Number == b.Number || b.Number <= a.Number {
		t.Errorf("numbers should be unique and increasing, got %d then %d", a.Number, b.Number)
	}
}

func TestStaffRegistrationClosedWithoutCode(t *testing.T) {
	t.Setenv("ADMIN_REGISTRATION_CODE", "")
	h := newHarness(t, "")
	email := uniqueEmail()
	rec := h.do("POST", "/admin/register", url.Values{"full_name": {"Eve"}, "email": {email}, "password": {"password123"}, "registration_code": {""}}, nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status %d, want 403 while registration is closed", rec.Code)
	}
	if _, err := h.st.UserByEmail(h.ctx, email); err == nil {
		t.Error("an empty code must never register anyone")
	}
}

func TestStaffSignInThenApprove(t *testing.T) {
	h := newHarness(t, testRegCode)
	staff := h.registerStaff("Wanjiru K")
	custID, _ := h.customer()
	loanID := h.pendingLoan(custID)
	queue := fmt.Sprintf("/admin/loans/%d", loanID)

	if rec := h.do("GET", "/admin/loans", nil, nil); rec.Code != 303 || rec.Header().Get("Location") != "/admin/login" {
		t.Errorf("signed out: %d -> %q, want redirect to /admin/login", rec.Code, rec.Header().Get("Location"))
	}

	bad := staff
	bad.Password = "nope nope"
	r1 := h.staffLogin(bad, staff.Ref)
	r2 := h.staffLogin(staff, "9999999")
	if r1.Code != 401 || r2.Code != 401 || cookieFrom(r1) != nil || cookieFrom(r2) != nil {
		t.Errorf("bad credentials: %d and %d, want 401 and no cookie", r1.Code, r2.Code)
	}

	rec := h.staffLogin(staff, strconv.FormatInt(staff.Number, 10))
	c := cookieFrom(rec)
	if rec.Code != 303 || rec.Header().Get("Location") != "/admin/loans" || c == nil {
		t.Fatalf("staff sign in: %d -> %q, cookie %v", rec.Code, rec.Header().Get("Location"), c)
	}
	if rec := h.staffLogin(staff, strings.ToLower(staff.Ref)); rec.Code != 303 {
		t.Errorf("lower-case STF- prefix: status %d, want 303", rec.Code)
	}

	for _, path := range []string{"/admin/loans", queue} {
		page := h.do("GET", path, nil, c)
		if page.Code != 200 || !strings.Contains(page.Body.String(), staff.Ref) {
			t.Errorf("GET %s: status %d, staff number shown = %v", path, page.Code, strings.Contains(page.Body.String(), staff.Ref))
		}
	}

	rec = h.do("POST", queue+"/status", url.Values{"action": {"approve"}}, c)
	if rec.Code != 303 || !strings.Contains(rec.Header().Get("Location"), "info=") {
		t.Fatalf("approve: %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	l := h.loan(loanID)
	if l.Status != "approved" || l.DecidedAt == nil || l.DecidedByStaffNum != staff.Number || l.DecidedByName != "Wanjiru K" {
		t.Errorf("approval not recorded against the staff member: %+v", l)
	}
	if page := h.do("GET", queue, nil, c); !strings.Contains(page.Body.String(), "Approved by") {
		t.Error("loan page doesn't show who approved it")
	}

	rec = h.do("POST", queue+"/status", url.Values{"action": {"approve"}}, c)
	if !strings.Contains(rec.Header().Get("Location"), "error=") {
		t.Errorf("approving twice should be refused, got %q", rec.Header().Get("Location"))
	}

	rec = h.do("POST", "/logout", nil, c)
	if !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
		t.Errorf("staff logout went to %q", rec.Header().Get("Location"))
	}
	if rec := h.do("GET", "/admin/loans", nil, c); rec.Code != 303 {
		t.Errorf("old session still works after logout: %d", rec.Code)
	}
}

func TestRejectIsRecorded(t *testing.T) {
	h := newHarness(t, testRegCode)
	staff := h.registerStaff("Rita")
	c := cookieFrom(h.staffLogin(staff, staff.Ref))
	custID, _ := h.customer()
	id := h.pendingLoan(custID)
	h.do("POST", fmt.Sprintf("/admin/loans/%d/status", id), url.Values{"action": {"reject"}}, c)
	if l := h.loan(id); l.Status != "rejected" || l.DecidedByStaffNum != staff.Number {
		t.Errorf("rejection not recorded: %+v", l)
	}
}

func TestCustomersCannotReachStaffPages(t *testing.T) {
	h := newHarness(t, testRegCode)
	custID, cust := h.customer()
	id := h.pendingLoan(custID)
	path := fmt.Sprintf("/admin/loans/%d", id)

	for _, p := range []string{"/admin/loans", path} {
		if rec := h.do("GET", p, nil, cust); rec.Code != http.StatusNotFound {
			t.Errorf("customer GET %s: %d, want 404", p, rec.Code)
		}
	}
	if rec := h.do("POST", path+"/status", url.Values{"action": {"approve"}}, cust); rec.Code != http.StatusNotFound {
		t.Errorf("customer approving: %d, want 404", rec.Code)
	}
	if l := h.loan(id); l.Status != "pending" {
		t.Errorf("a customer changed a loan to %q", l.Status)
	}
}

func TestStaffNumberIsRequired_CustomerLoginIsNotEnough(t *testing.T) {
	h := newHarness(t, testRegCode)
	staff := h.registerStaff("Sam")
	rec := h.do("POST", "/login", url.Values{"email": {staff.Email}, "password": {staff.Password}}, nil)
	c := cookieFrom(rec)
	if c == nil {
		t.Fatalf("customer sign-in failed: %d", rec.Code)
	}
	rec = h.do("GET", "/admin/loans", nil, c)
	if rec.Code != 303 || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
		t.Errorf("customer-page session on staff pages: %d -> %q, want redirect to /admin/login", rec.Code, rec.Header().Get("Location"))
	}
}

func TestStaffCannotDecideTheirOwnLoan(t *testing.T) {
	h := newHarness(t, testRegCode)
	staff := h.registerStaff("Pat")
	c := cookieFrom(h.staffLogin(staff, staff.Ref))
	u, _ := h.st.UserByEmail(h.ctx, staff.Email)
	id := h.pendingLoan(u.ID)

	rec := h.do("POST", fmt.Sprintf("/admin/loans/%d/status", id), url.Values{"action": {"approve"}}, c)
	if !strings.Contains(rec.Header().Get("Location"), "error=") {
		t.Errorf("self-approval should be refused, got %q", rec.Header().Get("Location"))
	}
	if l := h.loan(id); l.Status != "pending" || l.DecidedAt != nil {
		t.Errorf("staff approved their own loan: %+v", l)
	}
}

func TestStaffSignInLockout(t *testing.T) {
	h := newHarness(t, testRegCode)
	staff := h.registerStaff("Lou")
	bad := staff
	bad.Password = "wrong wrong"
	for i := 0; i < 5; i++ {
		if rec := h.staffLogin(bad, staff.Ref); rec.Code != 401 {
			t.Fatalf("attempt %d: %d, want 401", i+1, rec.Code)
		}
	}
	if rec := h.staffLogin(staff, staff.Ref); rec.Code != http.StatusTooManyRequests || cookieFrom(rec) != nil {
		t.Errorf("after 5 failures: %d, want 429 with no cookie", rec.Code)
	}
}

func TestRegistrationCodeGuessingIsLimited(t *testing.T) {
	h := newHarness(t, testRegCode)
	try := func(code string) int {
		return h.do("POST", "/admin/register", url.Values{"full_name": {"X"}, "email": {uniqueEmail()}, "password": {"password123"}, "registration_code": {code}}, nil).Code
	}
	for i := 0; i < 5; i++ {
		if got := try("guess" + strconv.Itoa(i)); got != 403 {
			t.Fatalf("guess %d: %d, want 403", i, got)
		}
	}
	if got := try(testRegCode); got != http.StatusTooManyRequests {
		t.Errorf("after 5 wrong codes even the right one is refused for a while, got %d", got)
	}
}
