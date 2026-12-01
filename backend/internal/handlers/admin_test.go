package handlers

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"time"

	"loanscore/backend/internal/store"
)

func testLoan() *store.AdminLoan {
	l := &store.AdminLoan{FullName: "Grace O'Brien", Email: "grace@example.com", UserID: 7, Confidence: 0.91}
	l.ID, l.Status, l.AmountKES, l.MonthlyInstallmentKES = 42, "pending", 120000, 25000
	l.CreatedAt = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return l
}

func testProfile(updated time.Time) *store.AdminProfile {
	return &store.AdminProfile{
		Profile: store.Profile{Age: 34, AnnualIncomeKES: 600000, HomeOwnership: "RENT", EmploymentYears: 4.5,
			LoanIntent: "VENTURE", RequestedAmountKES: 150000, DefaultOnFile: "Y", CreditHistoryYears: 6},
		UpdatedAt: updated,
	}
}

func TestBuildReviewFigures(t *testing.T) {
	scored := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	a := &store.Assessment{ID: 1, Approved: true, AmountKES: 150000, Probability: 0.91, CreatedAt: scored}

	rv := buildReview(testLoan(), testProfile(scored.Add(-time.Hour)), a)
	if rv.MonthlyIncomeKES != 50000 {
		t.Errorf("monthly income = %v, want 50000", rv.MonthlyIncomeKES)
	}
	if math.Abs(rv.LoanShareOfIncome-0.2) > 1e-9 {
		t.Errorf("loan share = %v, want 0.2", rv.LoanShareOfIncome)
	}
	if math.Abs(rv.InstallmentShare-0.5) > 1e-9 {
		t.Errorf("instalment share = %v, want 0.5", rv.InstallmentShare)
	}
	if rv.ProfileChanged {
		t.Error("profile edited before the assessment should not be flagged")
	}
	if !buildReview(testLoan(), testProfile(scored.Add(time.Hour)), a).ProfileChanged {
		t.Error("profile edited after the assessment should be flagged")
	}
}

func TestBuildReviewMissingData(t *testing.T) {
	rv := buildReview(testLoan(), nil, nil) // must not panic or divide by zero
	if rv.Profile != nil || rv.ProfileChanged || rv.LoanShareOfIncome != 0 {
		t.Errorf("unexpected review with no data: %+v", rv)
	}
	zero := testProfile(time.Now())
	zero.AnnualIncomeKES = 0
	rv = buildReview(testLoan(), zero, nil)
	if rv.LoanShareOfIncome != 0 || rv.InstallmentShare != 0 {
		t.Errorf("zero income should give zero shares, got %+v", rv)
	}
}

func render(t *testing.T, page string, data map[string]any) string {
	t.Helper()
	var buf bytes.Buffer
	if err := New(Deps{}).tpl[page].ExecuteTemplate(&buf, "base", data); err != nil {
		t.Fatalf("render %s: %v", page, err)
	}
	return buf.String()
}

func TestAdminLoanPageShowsApplicantAndApprove(t *testing.T) {
	scored := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	a := &store.Assessment{Approved: true, AmountKES: 150000, Probability: 0.91, CreatedAt: scored}
	l := testLoan()
	out := render(t, "admin_loan", map[string]any{
		"Loan": l, "Review": buildReview(l, testProfile(scored.Add(time.Hour)), a),
	})
	for _, want := range []string{
		"Applicant", "Renting", "Business", "34", "91%", "Approve, up to", `value="approve"`,
		"changed their details", // edited after scoring
		"Previous default on file",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	// The name goes into a JS string in confirm(); the apostrophe must not be able to break out of it.
	if strings.Contains(out, "for Grace O'Brien?") {
		t.Error("apostrophe in a name was not escaped inside the confirm() script")
	}
}

func TestAdminLoanPageWithoutProfile(t *testing.T) {
	l := testLoan()
	out := render(t, "admin_loan", map[string]any{"Loan": l, "Review": buildReview(l, nil, nil)})
	if !strings.Contains(out, "no saved details") {
		t.Error("a missing profile should be called out, not hidden")
	}
}

func TestAdminQueuePage(t *testing.T) {
	l := testLoan()
	tabs := []queueTab{{Key: "pending", Label: "Pending", Count: 1, AmountKES: 120000, Active: true}, {Key: "all", Label: "All", Count: 3}}
	type row struct {
		store.AdminLoan
		OutstandingKES float64
		Active         bool
	}
	l.LoanIntent, l.IncomeKES = "VENTURE", 600000
	out := render(t, "admin_loans", map[string]any{"Loans": []row{{AdminLoan: *l}}, "Tabs": tabs, "Status": "pending"})
	for _, want := range []string{"/admin/loans?status=all", "LN-000042", "Business", "91%", "Review"} {
		if !strings.Contains(out, want) {
			t.Errorf("queue is missing %q", want)
		}
	}
	empty := render(t, "admin_loans", map[string]any{"Loans": []row{}, "Tabs": tabs, "Status": "pending"})
	if !strings.Contains(empty, "Nothing is waiting for a decision") {
		t.Error("empty pending queue should say so")
	}
}
