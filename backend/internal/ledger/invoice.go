package ledger

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/go-pdf/fpdf"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

//go:embed fonts/DejaVuSansCondensed.ttf
var fontRegular []byte

//go:embed fonts/DejaVuSansCondensed-Bold.ttf
var fontBold []byte

// rupees formats paise as ₹1,23,456.78 (Indian grouping).
func rupees(paise int64) string {
	neg := paise < 0
	if neg {
		paise = -paise
	}
	whole, frac := paise/100, paise%100
	s := fmt.Sprint(whole)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	out := fmt.Sprintf("₹%s.%02d", s, frac)
	if neg {
		return "−" + out
	}
	return out
}

// InvoiceTax splits the GST on commission: CGST + SGST inside our state,
// IGST when the restaurant is registered in another state.
type InvoiceTax struct {
	CGST, SGST, IGST int64
}

func splitGST(total int64, ourState, theirGSTIN string) InvoiceTax {
	if theirGSTIN != "" && len(theirGSTIN) >= 2 && theirGSTIN[:2] != ourState {
		return InvoiceTax{IGST: total}
	}
	c := total / 2
	return InvoiceTax{CGST: c, SGST: total - c}
}

// adsSAC is the service code for selling internet advertising space.
const adsSAC = "998365"

// WriteInvoice renders the commission tax invoice for a payout, with the
// payout statement underneath, as a PDF.
func WriteInvoice(out io.Writer, p ledgerdb.LedgerPayout, f Finance) error {
	var b Billing
	_ = json.Unmarshal(p.Billing, &b)
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("dv", "", fontRegular)
	pdf.AddUTF8FontFromBytes("dv", "B", fontBold)
	pdf.SetMargins(15, 15, 15)
	pdf.SetTitle("Commission invoice "+p.InvoiceNo, true)
	pdf.SetAuthor(f.CompanyName, true)
	pdf.AddPage()

	font := func(style string, size float64) { pdf.SetFont("dv", style, size) }
	line := func(h float64, s string) { pdf.MultiCell(0, h, s, "", "L", false) }

	font("B", 16)
	line(8, "Tax invoice")
	font("", 9)
	line(5, "Commission for listing and order services (original for recipient)")
	pdf.Ln(3)

	// Supplier and recipient side by side.
	y := pdf.GetY()
	font("B", 10)
	pdf.Cell(90, 5, "From")
	pdf.Cell(0, 5, "To")
	pdf.Ln(5)
	font("", 9)
	left := []string{f.CompanyName, f.Address}
	if f.GSTIN != "" {
		left = append(left, "GSTIN: "+f.GSTIN)
	} else {
		left = append(left, "GSTIN: not set (admin Settings → Company and payouts)")
	}
	if f.PAN != "" {
		left = append(left, "PAN: "+f.PAN)
	}
	left = append(left, "State code: "+f.StateCode)
	right := []string{b.LegalName, b.Name, b.Address}
	if b.GSTIN != "" {
		right = append(right, "GSTIN: "+b.GSTIN)
	} else {
		right = append(right, "Unregistered for GST")
	}
	if b.FSSAI != "" {
		right = append(right, "FSSAI: "+b.FSSAI)
	}
	pdf.SetXY(15, y+5)
	pdf.MultiCell(85, 4.5, strings.Join(left, "\n"), "", "L", false)
	ly := pdf.GetY()
	pdf.SetXY(105, y+5)
	pdf.MultiCell(90, 4.5, strings.Join(right, "\n"), "", "L", false)
	pdf.SetY(max(ly, pdf.GetY()) + 4)

	font("", 9)
	place := "Same state (CGST + SGST)"
	tax := splitGST(p.CommissionGstPaise+p.AdsGstPaise, f.StateCode, b.GSTIN)
	if tax.IGST > 0 {
		place = "Other state (IGST)"
	}
	meta := [][2]string{
		{"Invoice number", p.InvoiceNo},
		{"Invoice date", p.InvoiceDate.Time.Format("02 Jan 2006")},
		{"Period", p.PeriodStart.Time.Format("02 Jan") + " to " + p.PeriodEnd.Time.Format("02 Jan 2006")},
		{"Place of supply", place},
		{"Reverse charge", "No"},
	}
	for _, m := range meta {
		pdf.CellFormat(40, 5, m[0], "", 0, "L", false, 0, "")
		pdf.CellFormat(0, 5, m[1], "", 1, "L", false, 0, "")
	}
	pdf.Ln(3)

	// Invoice lines.
	head := func(cols []string, widths []float64) {
		font("B", 9)
		pdf.SetFillColor(240, 240, 240)
		for i, c := range cols {
			align := "R"
			if i == 0 {
				align = "L"
			}
			pdf.CellFormat(widths[i], 7, c, "B", 0, align, true, 0, "")
		}
		pdf.Ln(-1)
		font("", 9)
	}
	row := func(cells []string, widths []float64, bold bool) {
		if bold {
			font("B", 9)
		}
		for i, c := range cells {
			align := "R"
			if i == 0 {
				align = "L"
			}
			pdf.CellFormat(widths[i], 6, c, "", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
		font("", 9)
	}
	w := []float64{80, 25, 25, 50}
	head([]string{"Description", "SAC", "Rate", "Amount"}, w)
	pct := func(bp int64) string { return fmt.Sprintf("%g%%", float64(bp)/100) }
	rate := "—"
	if p.FoodPaise > 0 {
		rate = fmt.Sprintf("%.1f%%", float64(p.CommissionPaise)*100/float64(p.FoodPaise))
	}
	row([]string{fmt.Sprintf("Commission on %s food sold (%d orders)", rupees(p.FoodPaise), p.Orders), f.SAC, rate, rupees(p.CommissionPaise)}, w, false)
	if p.AdsPaise > 0 {
		row([]string{"Sponsored listings in the app (paid clicks)", adsSAC, "", rupees(p.AdsPaise)}, w, false)
	}
	if tax.IGST > 0 {
		row([]string{"IGST", "", pct(1800), rupees(tax.IGST)}, w, false)
	} else {
		row([]string{"CGST", "", pct(900), rupees(tax.CGST)}, w, false)
		row([]string{"SGST", "", pct(900), rupees(tax.SGST)}, w, false)
	}
	pdf.Line(15, pdf.GetY(), 195, pdf.GetY())
	row([]string{"Total invoice value", "", "", rupees(p.CommissionPaise + p.CommissionGstPaise + p.AdsPaise + p.AdsGstPaise)}, w, true)
	font("", 8)
	line(4, "Already deducted from your payout below; nothing to pay.")
	pdf.Ln(5)

	// Payout statement.
	font("B", 12)
	line(7, "Payout statement")
	w2 := []float64{130, 50}
	head([]string{"", "Amount"}, w2)
	row([]string{fmt.Sprintf("Food sold (%d orders, after discounts you funded)", p.Orders), rupees(p.FoodPaise)}, w2, false)
	row([]string{"Less commission", rupees(-p.CommissionPaise)}, w2, false)
	row([]string{"Less GST on commission (18%)", rupees(-p.CommissionGstPaise)}, w2, false)
	if p.AdsPaise > 0 {
		row([]string{"Less ads, with 18% GST", rupees(-p.AdsPaise - p.AdsGstPaise)}, w2, false)
	}
	if p.AdjustmentsPaise != 0 {
		row([]string{"Adjustments (food paid for on failed orders, less penalties)", rupees(p.AdjustmentsPaise)}, w2, false)
	}
	row([]string{"Earned", rupees(p.NetPaise)}, w2, true)
	tdsNote := "Less TDS (income tax, e-commerce)"
	if !b.HasPAN {
		tdsNote += " at the higher rate: no PAN on file"
	}
	row([]string{tdsNote, rupees(-p.TdsPaise)}, w2, false)
	if p.TcsPaise > 0 {
		row([]string{"Less TCS (GST)", rupees(-p.TcsPaise)}, w2, false)
	}
	pdf.Line(15, pdf.GetY(), 195, pdf.GetY())
	row([]string{"Paid to your bank", rupees(p.PayPaise)}, w2, true)
	font("", 8)
	bank := "Bank account: not on file"
	if b.BankLast4 != "" {
		bank = "Bank account ending " + b.BankLast4 + ", IFSC " + b.BankIFSC
	}
	if p.Reference != "" {
		bank += ". Bank reference (UTR): " + p.Reference
	}
	line(4, bank)
	pdf.Ln(3)
	line(4, fmt.Sprintf("GST of %s on the food was paid by %s under section 9(5) of the CGST Act; you don't pay GST on these orders. "+
		"TDS is shown in your Form 26AS. Order-by-order detail: download the statement CSV from Payouts.", rupees(p.FoodGstPaise), f.CompanyName))
	line(4, "This is a computer-generated invoice and needs no signature.")
	return pdf.Output(out)
}
