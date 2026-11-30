package states_test

import (
	"testing"

	"github.com/nexteggapp/taxcalcs/money"
	"github.com/nexteggapp/taxcalcs/returns/rules/federal"
	returnsv1 "github.com/nexteggapp/taxcalcs/returns/v1"
	commonv1 "github.com/nexteggapp/taxprotos/go/common/v1"
	formw2 "github.com/nexteggapp/taxprotos/go/us/federal/v1/form_w2"
	formsc1040 "github.com/nexteggapp/taxprotos/go/us/state/sc/v1/form_sc1040"
)

// There is no Go income tax calculator for South Carolina, so these tests check
// the SC1040 against figures worked by hand from the 2025 SC1040, its
// instructions (SC1040 Instructions) and the SC1040TT tax tables.
//
// The SC1040TT tables give, for each row, the tax on the middle of the row:
// 0% up to $3,560, 3% from $3,560 to $17,830, and 6% less $642 above that.
// Rows are $50 wide below $7,000 and $100 wide from $7,000 to $100,000; from
// $100,000 the rate schedule applies to the income itself (6% less $642).

func scInputs(
	status returnsv1.FilingStatusElection,
	taxpayer *returnsv1.Person,
	spouse *returnsv1.Person,
	dependents []*returnsv1.Dependent,
	w2s []*formw2.FormW2,
	scIn *returnsv1.SouthCarolinaInputs,
) *returnsv1.ReturnInputs {
	marital := returnsv1.MaritalStatus_MARITAL_STATUS_NEVER_MARRIED
	if spouse != nil {
		marital = returnsv1.MaritalStatus_MARITAL_STATUS_MARRIED
	}
	var w2Docs []*returnsv1.W2Document
	for i, w := range w2s {
		personID := taxpayer.Id
		if i == 1 && spouse != nil {
			personID = spouse.Id
		}
		w2Docs = append(w2Docs, &returnsv1.W2Document{Id: w2Id(i), Person: personID, Form: w})
	}
	return &returnsv1.ReturnInputs{
		SchemaVersion: 1,
		TaxYear:       2025,
		Federal: &returnsv1.Federal1040Inputs{
			Household: &returnsv1.Household{
				MaritalStatus: marital,
				Taxpayer:      taxpayer,
				Spouse:        spouse,
				Dependents:    dependents,
			},
			Elections: &returnsv1.Elections{FilingStatus: status},
			Documents: &returnsv1.Documents{W2S: w2Docs},
		},
		States: []*returnsv1.StateInputs{
			{State: "SC", Inputs: &returnsv1.StateInputs_Sc{Sc: scIn}},
		},
	}
}

func scW2(wages, fedWithheld, scWithheld int64) *formw2.FormW2 {
	return &formw2.FormW2{
		WagesTipsOtherCompensation: cents(wages),
		FederalTaxWithheld:         cents(fedWithheld),
		StateTaxWithholding: []*commonv1.StateTaxWithholding{
			{State: "SC", StateIncome: cents(wages), TaxWithheld: cents(scWithheld)},
		},
	}
}

func prepareSC(t *testing.T, in *returnsv1.ReturnInputs) (*returnsv1.SouthCarolinaReturn, *formsc1040.FormSC1040) {
	t.Helper()
	eng, err := federal.DefaultEngine()
	if err != nil {
		t.Fatal(err)
	}
	out, err := eng.Prepare(in)
	if err != nil {
		t.Fatal(err)
	}
	ret := out.GetStates()[0].GetSc()
	if ret == nil {
		t.Fatalf("expected a South Carolina return, got %v", out.GetStates()[0])
	}
	if ret.GetStatus() != returnsv1.ReturnStatus_RETURN_STATUS_COMPLETE {
		t.Errorf("expected a complete return, got %v: %v", ret.GetStatus(), ret.GetDiagnostics())
	}
	return ret, ret.GetForms().GetFormSc1040()
}

// A single filer with wages.
//
//   - Line 1: federal taxable income, $60,000 wages less the $15,750 2025
//     federal standard deduction = $44,250.
//   - Line e: South Carolina follows the Code as amended through December
//     31, 2024, so it adds back the 2025 increase in the standard deduction,
//     $15,750 − $15,000 = $750 (SC Information Letter #26-4 (Revised),
//     item 1).
//   - Line 4: no subtractions; no dependents (line w $0).
//   - Line 5: $44,250 + $750 = $45,000.
//   - Line 6: SC1040TT row $45,000–$45,100, middle $45,050:
//     $45,050 × 6% − $642 = $2,703 − $642 = $2,061.
//   - Lines 10, 15: $2,061.
//   - Line 16: SC withholding $2,500. Line 23: $2,500.
//   - Line 24: $2,500 − $2,061 = $439 overpayment; line 30 refund $439.
func TestSouthCarolinaSingle(t *testing.T) {
	in := scInputs(
		returnsv1.FilingStatusElection_FILING_STATUS_ELECTION_SINGLE,
		ilPerson("sam", 1990, 4, 2, false, false), nil, nil,
		[]*formw2.FormW2{scW2(60000_00, 6000_00, 2500_00)},
		&returnsv1.SouthCarolinaInputs{},
	)
	ret, f := prepareSC(t, in)

	want(t, "Line 1 Federal taxable income", f.GetFederalTaxableIncome(), money.USCents(44250_00))
	want(t, "Line e Other additions", f.GetOtherAdditions(), money.USCents(750_00))
	want(t, "Line 4 Total subtractions", f.GetTotalSubtractions(), money.USCents(0))
	want(t, "Line 5 Income subject to tax", f.GetIncomeSubjectToTax(), money.USCents(45000_00))
	want(t, "Line 6 Tax", f.GetTax(), money.USCents(2061_00))
	want(t, "Line 15 Tax after credits", f.GetTaxAfterNonrefundableCredits(), money.USCents(2061_00))
	want(t, "Line 16 SC withholding", f.GetSouthCarolinaTaxWithheld(), money.USCents(2500_00))
	want(t, "Line 23 Total payments", f.GetTotalPayments(), money.USCents(2500_00))
	want(t, "Line 24 Overpayment", f.GetOverpayment(), money.USCents(439_00))
	want(t, "Line 30 Refund", f.GetRefund(), money.USCents(439_00))
	want(t, "Line 34 Balance due", f.GetBalanceDue(), money.USCents(0))
	want(t, "Summary total tax", ret.GetSummary().GetTotalTax(), money.USCents(2061_00))
}

// A married couple filing jointly with two children, one under 6.
//
//   - Line 1: wages $95,000 + $45,000 = $140,000 less the $31,500 2025
//     joint standard deduction = $108,500.
//   - Line e: the 2025 increase in the joint standard deduction,
//     $31,500 − $30,000 = $1,500. Line 3: $110,000.
//   - Line t: one dependent under 6 on December 31 × $4,930 = $4,930
//     (instructions, line t worksheet).
//   - Line w: two dependents × $4,930 = $9,860 (instructions, line w
//     worksheet).
//   - Line 4: $4,930 + $9,860 = $14,790.
//   - Line 5: $110,000 − $14,790 = $95,210.
//   - Line 6: SC1040TT row $95,200–$95,300, middle $95,250:
//     $95,250 × 6% − $642 = $5,715 − $642 = $5,073.
//   - Line 11: child and dependent care credit, an input, $100.
//   - Line 14: $100. Line 15: $5,073 − $100 = $4,973.
//   - Line 16: withholding $4,000 + $2,000 = $6,000. Line 23: $6,000.
//   - Line 24: $6,000 − $4,973 = $1,027; line 30 refund $1,027.
func TestSouthCarolinaMarriedFilingJointlyWithChildren(t *testing.T) {
	in := scInputs(
		returnsv1.FilingStatusElection_FILING_STATUS_ELECTION_MARRIED_FILING_JOINTLY,
		ilPerson("ann", 1985, 3, 15, false, false),
		ilPerson("ben", 1984, 8, 20, false, false),
		[]*returnsv1.Dependent{
			ilDependent("cal", 2021, 6, 1),
			ilDependent("dee", 2015, 9, 9),
		},
		[]*formw2.FormW2{scW2(95000_00, 9000_00, 4000_00), scW2(45000_00, 3000_00, 2000_00)},
		&returnsv1.SouthCarolinaInputs{ChildAndDependentCareCredit: cents(100_00)},
	)
	_, f := prepareSC(t, in)

	if f.GetDependents() != 2 || f.GetDependentsUnder_6() != 1 {
		t.Errorf("dependents = %d, under 6 = %d; want 2 and 1", f.GetDependents(), f.GetDependentsUnder_6())
	}
	want(t, "Line 1 Federal taxable income", f.GetFederalTaxableIncome(), money.USCents(108500_00))
	want(t, "Line t Dependents under 6", f.GetYoungDependentsDeduction(), money.USCents(4930_00))
	want(t, "Line w Dependent exemption", f.GetDependentExemption(), money.USCents(9860_00))
	want(t, "Line 4 Total subtractions", f.GetTotalSubtractions(), money.USCents(14790_00))
	want(t, "Line e Other additions", f.GetOtherAdditions(), money.USCents(1500_00))
	want(t, "Line 5 Income subject to tax", f.GetIncomeSubjectToTax(), money.USCents(95210_00))
	want(t, "Line 6 Tax", f.GetTax(), money.USCents(5073_00))
	want(t, "Line 14 Nonrefundable credits", f.GetTotalNonrefundableCredits(), money.USCents(100_00))
	want(t, "Line 15 Tax after credits", f.GetTaxAfterNonrefundableCredits(), money.USCents(4973_00))
	want(t, "Line 23 Total payments", f.GetTotalPayments(), money.USCents(6000_00))
	want(t, "Line 30 Refund", f.GetRefund(), money.USCents(1027_00))
	want(t, "Line 34 Balance due", f.GetBalanceDue(), money.USCents(0))
}

// A high-income single filer aged 65, with retirement income from their own
// plan.
//
//   - Line 1: wages $250,000 less the $15,750 standard deduction and the
//     $2,000 additional deduction for age 65 = $232,250. (The federal senior
//     deduction is phased out: 6% of $175,000 over $75,000 exceeds $6,000.)
//   - Line e: the 2025 increase in the single standard deduction, $750; the
//     $2,000 additional amount is unchanged. Line 3: $233,000.
//   - Line p-1: qualified retirement income, an input, $4,000; age 65 or
//     older, so up to $10,000 (instructions, line p): $4,000.
//   - Line q-1: $15,000 less the $4,000 on line p-1 = $11,000 (instructions,
//     line q-1 worksheet).
//   - Line 4: $4,000 + $11,000 = $15,000.
//   - Line 5: $233,000 − $15,000 = $218,000.
//   - Line 6: $100,000 or more, so the rate schedule:
//     $218,000 × 6% − $642 = $13,080 − $642 = $12,438.
//   - Line 16: withholding $12,000. Line 23: $12,000.
//   - Line 25: $12,438 − $12,000 = $438; line 34 balance due $438.
//
// The retirement income is given only as the SC input, so it is not in the
// federal figures here; the SC lines are what the test checks.
func TestSouthCarolinaHighIncomeSenior(t *testing.T) {
	in := scInputs(
		returnsv1.FilingStatusElection_FILING_STATUS_ELECTION_SINGLE,
		ilPerson("eve", 1960, 2, 10, false, false), nil, nil,
		[]*formw2.FormW2{scW2(250000_00, 50000_00, 12000_00)},
		&returnsv1.SouthCarolinaInputs{QualifiedRetirementIncomeTaxpayer: cents(4000_00)},
	)
	_, f := prepareSC(t, in)

	if f.GetTaxpayers_65OrOlder() != 1 {
		t.Errorf("taxpayers 65 or older = %d, want 1", f.GetTaxpayers_65OrOlder())
	}
	want(t, "Line 1 Federal taxable income", f.GetFederalTaxableIncome(), money.USCents(232250_00))
	want(t, "Line p-1 Retirement deduction", f.GetRetirementDeductionTaxpayer(), money.USCents(4000_00))
	want(t, "Line q-1 Age 65 deduction", f.GetAge_65DeductionTaxpayer(), money.USCents(11000_00))
	want(t, "Line 4 Total subtractions", f.GetTotalSubtractions(), money.USCents(15000_00))
	want(t, "Line e Other additions", f.GetOtherAdditions(), money.USCents(750_00))
	want(t, "Line 5 Income subject to tax", f.GetIncomeSubjectToTax(), money.USCents(218000_00))
	want(t, "Line 6 Tax", f.GetTax(), money.USCents(12438_00))
	want(t, "Line 23 Total payments", f.GetTotalPayments(), money.USCents(12000_00))
	want(t, "Line 25 Amount due", f.GetAmountDue(), money.USCents(438_00))
	want(t, "Line 30 Refund", f.GetRefund(), money.USCents(0))
	want(t, "Line 34 Balance due", f.GetBalanceDue(), money.USCents(438_00))
}

// The SC1040TT's worked example of the rate schedule: income subject to tax
// of $101,000 gives $101,000 × 6% − $642 = $5,418. Wages of $116,000 less the
// $15,750 standard deduction put $100,250 on line 1, and line e adds back the
// $750 increase in the standard deduction, so line 5 is $101,000.
//
// The tax tables, from the same booklet: $17,900–$18,000 is $435, and
// $3,600–$3,650 is $2. Wages of $32,950 and $18,625, less $15,750 plus $750,
// put $17,950 and $3,625 on line 5.
func TestSouthCarolinaPublishedTaxFigures(t *testing.T) {
	for _, c := range []struct {
		wages, income, tax int64
	}{
		{116000_00, 101000_00, 5418_00},
		{32950_00, 17950_00, 435_00},
		{18625_00, 3625_00, 2_00},
	} {
		in := scInputs(
			returnsv1.FilingStatusElection_FILING_STATUS_ELECTION_SINGLE,
			ilPerson("fay", 1992, 1, 5, false, false), nil, nil,
			[]*formw2.FormW2{scW2(c.wages, 0, 0)},
			&returnsv1.SouthCarolinaInputs{},
		)
		_, f := prepareSC(t, in)
		want(t, "Line 5 Income subject to tax", f.GetIncomeSubjectToTax(), money.USCents(c.income))
		want(t, "Line 6 Tax", f.GetTax(), money.USCents(c.tax))
	}
}
