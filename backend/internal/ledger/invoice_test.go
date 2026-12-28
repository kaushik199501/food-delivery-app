package ledger

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

func TestRupees(t *testing.T) {
	for in, want := range map[int64]string{0: "₹0.00", 5: "₹0.05", 99900: "₹999.00", 123456: "₹1,234.56", 1234567890: "₹1,23,45,678.90", -2500: "−₹25.00"} {
		if got := rupees(in); got != want {
			t.Errorf("rupees(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitGST(t *testing.T) {
	if got := splitGST(1873, "19", ""); got.CGST != 936 || got.SGST != 937 || got.IGST != 0 {
		t.Fatalf("same state: %+v", got)
	}
	if got := splitGST(1873, "19", "29ABCDE1234F1Z5"); got.IGST != 1873 || got.CGST != 0 {
		t.Fatalf("other state: %+v", got)
	}
}

func TestWeekStartAndFinancialYear(t *testing.T) {
	// Sunday 23:30 IST belongs to the week that started Monday the 21st.
	sun := time.Date(2026, 12, 27, 18, 0, 0, 0, time.UTC)
	if got := WeekStart(sun).Format(time.DateOnly); got != "2026-12-21" {
		t.Fatalf("week start %s", got)
	}
	// Monday 00:30 IST is already the next week.
	mon := time.Date(2026, 12, 27, 19, 0, 0, 0, time.UTC)
	if got := WeekStart(mon).Format(time.DateOnly); got != "2026-12-28" {
		t.Fatalf("week start %s", got)
	}
	if financialYear(time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)) != "2627" || financialYear(time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)) != "2728" {
		t.Fatal("financial year")
	}
}

func TestWithheld(t *testing.T) {
	f := DefaultFinance()
	if tds, tcs := withheld(f, Billing{HasPAN: true}, 1000000); tds != 1000 || tcs != 0 {
		t.Fatalf("with PAN: %d %d", tds, tcs)
	}
	if tds, _ := withheld(f, Billing{}, 1000000); tds != 50000 {
		t.Fatalf("without PAN: %d", tds)
	}
}

func TestFinanceValidate(t *testing.T) {
	if err := DefaultFinance().Validate(); err != nil {
		t.Fatal(err)
	}
	f := DefaultFinance()
	f.GSTIN, f.InvoicePrefix, f.TDSBasisPoints = "29ABCDE1234F1Z5", "inv-1", 5000
	if err := f.Validate(); err == nil {
		t.Fatal("bad settings accepted")
	}
}

func TestWriteInvoice(t *testing.T) {
	b, _ := json.Marshal(Billing{Name: "Thakurbari Kitchen", LegalName: "Thakurbari Foods LLP", Address: "Park Street, Kolkata", BankLast4: "1234", BankIFSC: "SBIN0001234"})
	d := func(s string) pgtype.Date {
		t, _ := time.Parse(time.DateOnly, s)
		return pgtype.Date{Time: t, Valid: true}
	}
	p := ledgerdb.LedgerPayout{
		ID: uuid.New(), PeriodStart: d("2026-12-21"), PeriodEnd: d("2026-12-27"), Orders: 3, FoodPaise: 136000,
		FoodGstPaise: 6800, CommissionPaise: 27200, CommissionGstPaise: 4896, NetPaise: 103904, TdsPaise: 136, PayPaise: 103768,
		InvoiceNo: "CI/2627/000001", InvoiceDate: d("2026-12-28"), Billing: b,
	}
	var buf bytes.Buffer
	if err := WriteInvoice(&buf, p, DefaultFinance()); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("INVOICE_OUT"); out != "" {
		_ = os.WriteFile(out, buf.Bytes(), 0o644)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) || buf.Len() < 2000 {
		t.Fatalf("not a PDF (%d bytes)", buf.Len())
	}
}
