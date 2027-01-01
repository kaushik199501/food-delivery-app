import Link from "next/link";

import { getT } from "@/lib/server";

export default async function NotFound() {
  const t = await getT();
  return (
    <div className="wrap page stack">
      <h1>{t("web.notFoundTitle")}</h1>
      <p>{t("web.notFoundBody")}</p>
      <div>
        <Link className="btn" href="/">
          {t("order.backHome")}
        </Link>
      </div>
    </div>
  );
}
