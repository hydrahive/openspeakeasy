// SPDX-License-Identifier: AGPL-3.0-or-later
// Rahmen für die Seiten ohne angemeldetes Konto (Anmeldung, Registrierung/Einladung annehmen,
// Einrichtung): Tills Speakeasy-Illustration (Projektgrafik, eigene Erstellung von Till mit ChatGPT,
// siehe THIRD_PARTY.md) als Hintergrund, darüber die eigentliche Karte (Login-/Registrierungs-/
// Einrichtungsformular) als `children`. Das ins Bild gemalte Schild „OpenSpeakeasy“ ersetzt die große
// Wortmarke; in der Karte selbst reicht das kleine Logo (siehe `.auth-logo` in styles.css).
//
// Zwei Bildgrößen (Vite-Asset-Import, CSP erlaubt nur img-src 'self'): die große (1672px breit) für
// breite/Desktop-Ansichten als Vollbild-Hintergrund, die kleine (960px) für schmale/Hochformat-Ansichten
// als Streifen oben (per <picture>/srcset, damit mobile Geräte nicht unnötig 300 KB laden).

import type { ReactNode } from "react";
import speakeasy960 from "../assets/speakeasy-960.webp";
import speakeasy1672 from "../assets/speakeasy-1672.webp";
import { Logo, Wordmark } from "../icons/Logo";

export function AuthScreen({ children }: { children: ReactNode }) {
  return (
    <main className="standalone auth-screen">
      <picture>
        <source media="(max-width: 720px)" srcSet={speakeasy960} />
        <img className="auth-bg" src={speakeasy1672} alt="" aria-hidden="true" />
      </picture>
      <div className="auth-wrap">
        <div className="auth-logo-sm">
          <Logo size={32} />
          <Wordmark />
        </div>
        {children}
      </div>
    </main>
  );
}
