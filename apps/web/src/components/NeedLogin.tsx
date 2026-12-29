"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import type { ReactNode } from "react";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import { loginPath } from "@/lib/urls";

import { Spinner } from "./ui";

/** Pages about you wait for the login; if there is none, they ask for it and come back here. */
export function NeedLogin({ children }: { children: ReactNode }) {
  const { t } = useI18n();
  const { ready, signedIn } = useSession();
  const path = usePathname();
  if (signedIn) return children;
  if (!ready) return <Spinner />;
  return (
    <div className="wrap page stack">
      <h1>{t("web.loginNeeded")}</h1>
      <div>
        <Link className="btn" href={loginPath(path)}>
          {t("web.login")}
        </Link>
      </div>
    </div>
  );
}
