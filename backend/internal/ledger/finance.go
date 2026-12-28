package ledger

import (
	"errors"
	"regexp"
	"strings"
)

// Finance is the admin-editable settings row "finance" (#25): who we are on
// commission invoices, and the tax withheld from restaurant payouts.
type Finance struct {
	CompanyName string `json:"company_name"`
	Address     string `json:"address"`
	GSTIN       string `json:"gstin"`
	PAN         string `json:"pan"`
	// GST state code of our registration ("19" is West Bengal). A restaurant
	// registered in another state is charged IGST instead of CGST + SGST.
	StateCode     string `json:"state_code"`
	InvoicePrefix string `json:"invoice_prefix"`
	SAC           string `json:"sac"`
	// Income tax (TDS) on e-commerce sales, on the gross food sold: 0.1%
	// with a PAN, 5% without one. GST TCS does not apply to restaurant food,
	// because we pay that GST ourselves under section 9(5); it stays 0 unless
	// the accountant says otherwise.
	TDSBasisPoints      int64 `json:"tds_bps"`
	TDSNoPANBasisPoints int64 `json:"tds_no_pan_bps"`
	TCSBasisPoints      int64 `json:"tcs_bps"`
	// Make the payouts for last week every Monday morning (India time), and
	// send them to the bank straight away.
	AutoRun  bool `json:"auto_run"`
	AutoSend bool `json:"auto_send"`
}

// DefaultFinance: placeholders the admin fills in before the first real payout.
func DefaultFinance() Finance {
	return Finance{
		CompanyName: "Your company Pvt Ltd", Address: "Kolkata, West Bengal", StateCode: "19",
		InvoicePrefix: "CI", SAC: "998599",
		TDSBasisPoints: 10, TDSNoPANBasisPoints: 500, TCSBasisPoints: 0,
		AutoRun: true, AutoSend: false,
	}
}

var (
	gstinRe  = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$`)
	panRe    = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	prefixRe = regexp.MustCompile(`^[A-Z0-9]{1,4}$`)
	stateRe  = regexp.MustCompile(`^[0-9]{2}$`)
	sacRe    = regexp.MustCompile(`^[0-9]{6}$`)
)

// Validate checks the values an admin typed.
func (f Finance) Validate() error {
	var bad []string
	if strings.TrimSpace(f.CompanyName) == "" || len(f.CompanyName) > 120 {
		bad = append(bad, "company name is required (up to 120 characters)")
	}
	if len(f.Address) > 300 {
		bad = append(bad, "address is too long")
	}
	if f.GSTIN != "" && !gstinRe.MatchString(f.GSTIN) {
		bad = append(bad, "GSTIN must look like 19ABCDE1234F1Z5")
	}
	if f.GSTIN != "" && !strings.HasPrefix(f.GSTIN, f.StateCode) {
		bad = append(bad, "GSTIN must start with the state code")
	}
	if f.PAN != "" && !panRe.MatchString(f.PAN) {
		bad = append(bad, "PAN must look like ABCDE1234F")
	}
	if !stateRe.MatchString(f.StateCode) {
		bad = append(bad, "state code is two digits, e.g. 19")
	}
	if !prefixRe.MatchString(f.InvoicePrefix) {
		bad = append(bad, "invoice prefix is 1 to 4 capital letters or digits")
	}
	if !sacRe.MatchString(f.SAC) {
		bad = append(bad, "SAC is six digits")
	}
	for _, v := range []int64{f.TDSBasisPoints, f.TDSNoPANBasisPoints, f.TCSBasisPoints} {
		if v < 0 || v > 2000 {
			bad = append(bad, "tax rates must be between 0% and 20%")
			break
		}
	}
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "; "))
	}
	return nil
}
