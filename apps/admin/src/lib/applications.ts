import type { ApplicationStatus } from "@fd/api-client";

export const STATUS_LABEL: Record<ApplicationStatus, string> = {
  submitted: "Waiting for review",
  changes_requested: "Sent back for changes",
  draft: "Still filling in",
  approved: "Approved",
  rejected: "Rejected",
};
