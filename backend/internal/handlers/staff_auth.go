package handlers

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"loanscore/backend/internal/store"
)

func staffRef(n int64) string { return fmt.Sprintf("STF-%d", n) }

func staffLabel(u *store.User) string { return staffRef(u.StaffNumber) }

func parseStaffNumber(raw string) (int64, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if rest, ok := strings.CutPrefix(s, "STF"); ok {
		s = strings.TrimLeft(rest, "-– ")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

func fakeCompare(pw string) {
	dummyOnce.Do(func() { dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password"), bcrypt.DefaultCost) })
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw))
}

const lockoutMessage = "Too many failed attempts. Wait 15 minutes, then try again."

func (s *Server) adminLoginForm(w http.ResponseWriter, r *http.Request) {
	if s.isStaff(s.currentUser(r)) {
		http.Redirect(w, r, "/admin/loans", http.StatusSeeOther)
		return
	}
	s.render(w, "admin_login", map[string]any{"Info": r.URL.Query().Get("info")}, 200)
}

func (s *Server) adminLogin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw := strings.TrimSpace(r.FormValue("staff_number"))
	pw := r.FormValue("password")
	n, parsed := parseStaffNumber(raw)
	ipKey, numKey := "staff-ip:"+clientIP(r), "staff-num:"+strconv.FormatInt(n, 10)
	fail := func(msg string, status int) {
		s.render(w, "admin_login", map[string]any{"Error": msg, "StaffNumber": raw}, status)
	}
	if s.limiter.blocked(ipKey) || (parsed && s.limiter.blocked(numKey)) {
		fail(lockoutMessage, http.StatusTooManyRequests)
		return
	}

	var u *store.User
	if parsed {
		u, _ = s.Store.UserByStaffNumber(ctx, n)
	}
	if u == nil {
		fakeCompare(pw)
	}
	if u == nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(pw)) != nil {
		s.limiter.fail(ipKey)
		if parsed {
			s.limiter.fail(numKey)
		}
		fail("Staff number or password is incorrect.", http.StatusUnauthorized)
		return
	}
	s.limiter.reset(ipKey)
	s.limiter.reset(numKey)

	if c, err := r.Cookie(cookieName); err == nil {
		_ = s.Store.DeleteSession(ctx, c.Value)
	}
	if err := s.openSession(ctx, w, u.ID, true); err != nil {
		log.Printf("staff session: %v", err)
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	log.Printf("staff %s signed in", staffRef(u.StaffNumber))
	http.Redirect(w, r, "/admin/loans", http.StatusSeeOther)
}

func (s *Server) adminRegisterForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, "admin_register", map[string]any{"Closed": s.AdminRegistrationCode == ""}, 200)
}

func (s *Server) adminRegister(w http.ResponseWriter, r *http.Request) {
	if s.AdminRegistrationCode == "" {
		s.render(w, "admin_register", map[string]any{"Closed": true}, http.StatusForbidden)
		return
	}
	name := strings.TrimSpace(r.FormValue("full_name"))
	rawEmail := strings.TrimSpace(r.FormValue("email"))
	fail := func(msg string, status int) {
		s.render(w, "admin_register", map[string]any{"Error": msg, "Name": name, "Email": rawEmail}, status)
	}

	ipKey := "staff-reg:" + clientIP(r)
	if s.limiter.blocked(ipKey) {
		fail(lockoutMessage, http.StatusTooManyRequests)
		return
	}
	given := []byte(strings.TrimSpace(r.FormValue("registration_code")))
	if subtle.ConstantTimeCompare(given, []byte(s.AdminRegistrationCode)) != 1 {
		s.limiter.fail(ipKey)
		fail("That registration code is not valid. Ask the person who manages staff access.", http.StatusForbidden)
		return
	}

	addr, err := mail.ParseAddress(rawEmail)
	pw := r.FormValue("password")
	switch {
	case name == "":
		fail("Enter your full name.", http.StatusUnprocessableEntity)
		return
	case err != nil:
		fail("Enter a valid email address.", http.StatusUnprocessableEntity)
		return
	case !validPassword(pw):
		fail("Use a password of 8 to 72 characters.", http.StatusUnprocessableEntity)
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	email := strings.ToLower(addr.Address)
	_, number, err := s.Store.CreateStaff(r.Context(), email, name, string(hash))
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			fail("An account with this email already exists.", http.StatusConflict)
			return
		}
		log.Printf("create staff: %v", err)
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	log.Printf("staff registered: %s (%s)", staffRef(number), email)

	body := fmt.Sprintf("Hello %s,\n\nYou are registered as staff. Your staff number is %s.\n\n"+
		"Sign in at %s/admin/login with this number and the password you chose.", name, staffRef(number), s.BaseURL)
	go func() {
		if err := s.Mail.Send(email, "Your staff number", body); err != nil {
			log.Printf("send staff number email: %v", err)
		}
	}()
	s.render(w, "admin_register", map[string]any{"Registered": true, "Name": name, "StaffNumber": staffRef(number)}, 200)
}
