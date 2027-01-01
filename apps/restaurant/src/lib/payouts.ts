import type { Payout, UpcomingPayout } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

/** One line of a payout breakdown: label key and amount (negative = taken off). */
export interface Row {
  key: MessageKey;
  paise: number;
  strong?: boolean;
}

/** The breakdown shown for the next payout and for each past one. */
export function breakdown(p: Payout | UpcomingPayout): Row[] {
  const rows: Row[] = [
    { key: "rest.pay.food", paise: p.food_paise },
    { key: "rest.pay.commission", paise: -p.commission_paise },
    { key: "rest.pay.commissionGst", paise: -p.commission_gst_paise },
  ];
  if (p.ads_paise > 0) rows.push({ key: "rest.pay.ads", paise: -p.ads_paise - p.ads_gst_paise });
  if (p.adjustments_paise !== 0) rows.push({ key: "rest.pay.adjust", paise: p.adjustments_paise });
  if (p.tds_paise > 0) rows.push({ key: "rest.pay.tds", paise: -p.tds_paise });
  if (p.tcs_paise > 0) rows.push({ key: "rest.pay.tcs", paise: -p.tcs_paise });
  rows.push({ key: "rest.pay.pay", paise: p.pay_paise, strong: true });
  return rows;
}

/** Status pill: class and label key. */
export function statusOf(s: Payout["status"]): { cls: string; key: MessageKey } {
  switch (s) {
    case "paid":
      return { cls: "pill pill-ok", key: "rest.pay.status.paid" };
    case "failed":
      return { cls: "pill pill-warn", key: "rest.pay.status.failed" };
    default:
      return { cls: "pill", key: s === "sending" ? "rest.pay.status.sending" : "rest.pay.status.ready" };
  }
}

/** File name for a payout's invoice: CI/2627/000001 → invoice-CI-2627-000001.pdf */
export function invoiceFile(no: string): string {
  return `invoice-${no.replaceAll("/", "-")}.pdf`;
}

/** Saves a downloaded file in the browser. */
export function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
