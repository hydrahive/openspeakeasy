// SPDX-License-Identifier: AGPL-3.0-or-later
// Platzhalter-Logo (freigegebener Grafik-Entwurf, "für den Anfang"): Name und Logo des Projekts stehen
// noch nicht endgültig fest. Diese EINE Datei ist bewusst die einzige Stelle, die das Bildzeichen
// zeichnet — zum Austauschen genügt es, die Pfade in <Logo> zu ersetzen (Farben über CSS-Variablen, siehe
// styles.css --ac). Verwendet an zwei Stellen: groß auf der Anmeldeseite (Login/Register/Invites-Rahmen)
// und klein als Kachel in der Server-Leiste (App.tsx).
//
// Motiv: Sprechblase (Kommunikation) mit einem Papierflieger darin (etwas abschicken).

export function Logo({ size = 48 }: { size?: number }) {
  return (
    <svg viewBox="0 0 48 48" width={size} height={size} aria-hidden="true" focusable="false">
      <path
        d="M8 10a4 4 0 0 1 4-4h24a4 4 0 0 1 4 4v18a4 4 0 0 1-4 4H19l-7 7v-7h-0a4 4 0 0 1-4-4V10z"
        fill="var(--ac, #5b8def)"
      />
      <path d="M15 24.5L33 15l-5.3 19-4-7.4-5.6 3.4 1.4-6.2z" fill="#eef3ff" />
    </svg>
  );
}

/** Wortmarke neben/unter dem Logo (Anmeldeseite). Eigener Baustein, damit die Anmeldeseite den Namen
 * nicht selbst zusammenbaut — auch der Text soll an einer einzigen Stelle austauschbar sein. */
export function Wordmark({ name = "shipit-connect" }: { name?: string }) {
  const i = name.indexOf("-");
  if (i < 0) return <span className="wordmark">{name}</span>;
  return (
    <span className="wordmark">
      <span className="wordmark-a">{name.slice(0, i)}</span>
      <span className="wordmark-b">{name.slice(i)}</span>
    </span>
  );
}
