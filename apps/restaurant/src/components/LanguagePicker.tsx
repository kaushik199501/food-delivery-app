"use client";

import { localeNames, locales, type Locale } from "@fd/i18n";

import { useI18n } from "@/lib/i18n";

export function LanguagePicker() {
  const { locale, setLocale, t } = useI18n();
  return (
    <label className="switch">
      <span className="sr-only">{t("common.language")}</span>
      <select
        aria-label={t("common.language")}
        value={locale}
        onChange={(e) => setLocale(e.target.value as Locale)}
        style={{ minHeight: 36, borderRadius: 8, border: "1px solid var(--line)", padding: "0 8px", background: "#fff" }}
      >
        {locales.map((l) => (
          <option key={l} value={l}>
            {localeNames[l]}
          </option>
        ))}
      </select>
    </label>
  );
}
