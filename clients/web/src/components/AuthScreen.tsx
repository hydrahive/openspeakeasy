// SPDX-License-Identifier: AGPL-3.0-or-later
// Rahmen für die Seiten ohne angemeldetes Konto (Anmeldung, Registrierung/Einladung annehmen):
// großes Logo mit Wortmarke über einer dezenten Hintergrund-Illustration (freigegebener Grafik-Entwurf,
// Punkt 3), darunter die eigentliche Karte (Login- bzw. Registrierungsformular) als `children`.

import type { ReactNode } from "react";
import { Logo, Wordmark } from "../icons/Logo";

/** Netz aus Punkten und Linien in den Demo-Farben, rein dekorativ, feste Koordinaten (kein Zufall, damit
 * Bildschirmfotos reproduzierbar sind). Sehr gedämpft, damit das Formular gut lesbar bleibt. */
function AuthBackground() {
  return (
    <svg className="auth-bg" viewBox="0 0 1440 900" preserveAspectRatio="xMidYMid slice" aria-hidden="true" focusable="false">
      <defs>
        <pattern id="auth-dots" width="60" height="60" patternUnits="userSpaceOnUse">
          <circle cx="2" cy="2" r="1.6" fill="var(--line)" />
        </pattern>
      </defs>
      <rect width="1440" height="900" fill="url(#auth-dots)" />
      <g fill="none" stroke="var(--ac)" strokeWidth="1.2" opacity=".35">
        <line x1="180" y1="150" x2="380" y2="260" />
        <line x1="380" y1="260" x2="320" y2="470" />
        <line x1="380" y1="260" x2="620" y2="200" />
        <line x1="1100" y1="180" x2="1260" y2="340" />
        <line x1="1100" y1="180" x2="960" y2="300" />
        <line x1="1200" y1="620" x2="1040" y2="700" />
        <line x1="1200" y1="620" x2="1340" y2="760" />
        <line x1="220" y1="700" x2="400" y2="760" />
      </g>
      <g fill="var(--ac)">
        <circle cx="180" cy="150" r="5" opacity=".5" />
        <circle cx="380" cy="260" r="7" opacity=".6" />
        <circle cx="320" cy="470" r="4" opacity=".4" />
        <circle cx="620" cy="200" r="4" opacity=".4" />
        <circle cx="1100" cy="180" r="6" opacity=".5" />
        <circle cx="1260" cy="340" r="4" opacity=".4" />
        <circle cx="960" cy="300" r="5" opacity=".45" />
        <circle cx="1200" cy="620" r="6" opacity=".5" />
        <circle cx="1040" cy="700" r="4" opacity=".4" />
        <circle cx="1340" cy="760" r="5" opacity=".45" />
        <circle cx="220" cy="700" r="4" opacity=".4" />
        <circle cx="400" cy="760" r="6" opacity=".5" />
      </g>
    </svg>
  );
}

export function AuthScreen({ children }: { children: ReactNode }) {
  return (
    <main className="standalone auth-screen">
      <AuthBackground />
      <div className="auth-wrap">
        <div className="auth-logo">
          <Logo size={72} />
          <Wordmark />
        </div>
        {children}
      </div>
    </main>
  );
}
