// SPDX-License-Identifier: AGPL-3.0-or-later
// Eigener Linien-Symbolsatz des Projekts (freigegebener Grafik-Entwurf, siehe
// _work/gui-demo-grafik/symbole/): ersetzt Emojis und Textzeichen in der Oberfläche durch gleich
// gezeichnete SVG-Symbole. Alle Symbole teilen Strichstärke (1.7), Rundungen und `currentColor`, damit sie
// sich in jede Textfarbe einfügen. Inline als React-Komponenten eingebunden (kein Nachladen zur Laufzeit).
//
// Jedes Symbol ist rein dekorativ: `aria-hidden="true"` fest eingebaut. Der zugängliche Name kommt immer
// vom umgebenden Element (Knopf mit aria-label/Text, Überschrift, …), nie vom Symbol selbst.

import type { SVGProps } from "react";

export type IconProps = Omit<SVGProps<SVGSVGElement>, "viewBox" | "fill" | "stroke" | "children"> & { size?: number };

function Base({ size = 20, children, className, ...rest }: IconProps & { children: React.ReactNode }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.7}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
      className={className ? `icon ${className}` : "icon"}
      {...rest}
    >
      {children}
    </svg>
  );
}

/** Raum (#) */
export function IconRoom(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M9 4v16M15 4v16M4 9h16M4 15h16" />
    </Base>
  );
}

/** Direktnachricht (@) */
export function IconDirectMessage(props: IconProps) {
  return (
    <Base {...props}>
      <circle cx="12" cy="12" r="3.6" />
      <path d="M15.6 10.6v2.6a2.4 2.4 0 0 0 4.8 0v-1.2C20.4 7.3 16.7 4.3 12.3 4.3a7.7 7.7 0 1 0 4.8 13.7" />
    </Base>
  );
}

/** Sprachkanal (Lautsprecher) */
export function IconVoiceChannel(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M4 9h3.2l5-4v14l-5-4H4z" />
      <path d="M16 9.3a4 4 0 0 1 0 5.4" />
      <path d="M18.6 6.8a7.6 7.6 0 0 1 0 10.4" />
    </Base>
  );
}

/** Forum */
export function IconForum(props: IconProps) {
  return (
    <Base {...props}>
      <rect x="9" y="3" width="12" height="9" rx="2.4" />
      <rect x="3" y="8.3" width="12" height="9" rx="2.4" />
      <path d="M6.3 17.3l-1.8 2.7v-2.7" />
    </Base>
  );
}

/** Bildschirm (teilen) */
export function IconScreen(props: IconProps) {
  return (
    <Base {...props}>
      <rect x="3" y="4" width="18" height="12.5" rx="1.6" />
      <path d="M9 20.3h6M12 16.5v3.8" />
    </Base>
  );
}

/** Editor */
export function IconEditor(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M4 20l.9-4L15.4 5.5a2 2 0 0 1 2.8 0l.3.3a2 2 0 0 1 0 2.8L8 19.1 4 20z" />
      <path d="M13.6 7.3l3.1 3.1" />
    </Base>
  );
}

/** Fernhilfe (Rettungsring) */
export function IconAssist(props: IconProps) {
  return (
    <Base {...props}>
      <circle cx="12" cy="12" r="8" />
      <circle cx="12" cy="12" r="3.3" />
      <path d="M6.2 6.2l3 3M17.8 6.2l-3 3M6.2 17.8l3-3M17.8 17.8l-3-3" />
    </Base>
  );
}

/** Moderation (Schild) */
export function IconModeration(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M12 3.2l7 2.8v5.3c0 5-3.3 8.3-7 9.5-3.7-1.2-7-4.5-7-9.5V6l7-2.8z" />
    </Base>
  );
}

/** Mikrofon */
export function IconMic(props: IconProps) {
  return (
    <Base {...props}>
      <rect x="9" y="3" width="6" height="11" rx="3" />
      <path d="M5.5 11a6.5 6.5 0 0 0 13 0" />
      <path d="M12 17.5v3M9 20.5h6" />
    </Base>
  );
}

/** Kopfhörer */
export function IconHeadset(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M4.5 13.5v-1.8a7.5 7.5 0 0 1 15 0v1.8" />
      <rect x="3" y="13" width="4" height="6.2" rx="1.5" />
      <rect x="17" y="13" width="4" height="6.2" rx="1.5" />
    </Base>
  );
}

/** Zahnrad (Einstellungen/Konto-Menü) */
export function IconGear(props: IconProps) {
  return (
    <Base {...props}>
      <circle cx="12" cy="12" r="3.1" />
      <rect x="11" y="1.7" width="2" height="3.2" rx="0.6" />
      <rect x="11" y="1.7" width="2" height="3.2" rx="0.6" transform="rotate(60 12 12)" />
      <rect x="11" y="1.7" width="2" height="3.2" rx="0.6" transform="rotate(120 12 12)" />
      <rect x="11" y="1.7" width="2" height="3.2" rx="0.6" transform="rotate(180 12 12)" />
      <rect x="11" y="1.7" width="2" height="3.2" rx="0.6" transform="rotate(240 12 12)" />
      <rect x="11" y="1.7" width="2" height="3.2" rx="0.6" transform="rotate(300 12 12)" />
    </Base>
  );
}

/** Plus (Raum anlegen, Direktnachricht beginnen, Datei anhängen als Zusatzknopf) */
export function IconPlus(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M12 5v14M5 12h14" />
    </Base>
  );
}

/** Senden */
export function IconSend(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M3 11.2L21 4l-7.2 18-2.5-7.5L3 11.2z" />
    </Base>
  );
}

/** Büroklammer (Datei anhängen) */
export function IconClip(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M8 13.6l6.6-6.6a3 3 0 1 1 4.2 4.2L10 19.9a5 5 0 1 1-7.1-7.1L13.2 2.6" />
    </Base>
  );
}

/** Anruf (Telefon) */
export function IconPhone(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M5 4h3.2l1.6 4.4-2 1.3a12 12 0 0 0 6.5 6.5l1.3-2 4.4 1.6V19a2 2 0 0 1-2 2A16 16 0 0 1 3 5a2 2 0 0 1 2-2z" />
    </Base>
  );
}

/** Auflegen */
export function IconHangup(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M5 4h3.2l1.6 4.4-2 1.3a12 12 0 0 0 6.5 6.5l1.3-2 4.4 1.6V19a2 2 0 0 1-2 2A16 16 0 0 1 3 5a2 2 0 0 1 2-2z" />
      <path d="M4 20L20 4" />
    </Base>
  );
}

/** Passwort anzeigen (offenes Auge) */
export function IconEye(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" />
      <circle cx="12" cy="12" r="3" />
    </Base>
  );
}

/** Passwort verbergen (durchgestrichenes Auge) */
export function IconEyeOff(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M2.5 12S6 5.5 12 5.5c2 0 3.6.6 4.9 1.4M21.5 12S18 18.5 12 18.5c-2 0-3.6-.6-4.9-1.4" />
      <path d="M9.5 9.8a3 3 0 0 0 4.2 4.2" />
      <path d="M3 3l18 18" />
    </Base>
  );
}

/** Bearbeiten (Stift) */
export function IconEdit(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M4 20l.9-4L15.4 5.5a2 2 0 0 1 2.8 0l.3.3a2 2 0 0 1 0 2.8L8 19.1 4 20z" />
      <path d="M13.6 7.3l3.1 3.1" />
    </Base>
  );
}

/** Antworten (Faden beginnen) */
export function IconReply(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M3 10l5-5M3 10l5 5" />
      <path d="M3 10h11a5 5 0 0 1 5 5v2" />
    </Base>
  );
}

/** Löschen (Papierkorb) */
export function IconTrash(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M4 7h16" />
      <path d="M9 7V4.8A1.8 1.8 0 0 1 10.8 3h2.4A1.8 1.8 0 0 1 15 4.8V7" />
      <path d="M6 7l1 13a2 2 0 0 0 2 1.8h6a2 2 0 0 0 2-1.8L18 7" />
      <path d="M10 11v6M14 11v6" />
    </Base>
  );
}

/** Kopieren (zwei Blätter) */
export function IconCopy(props: IconProps) {
  return (
    <Base {...props}>
      <rect x="9" y="9" width="11" height="11" rx="1.6" />
      <path d="M6 15H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v1" />
    </Base>
  );
}

/** Geschlossenes Schloss */
export function IconLock(props: IconProps) {
  return (
    <Base {...props}>
      <rect x="5" y="10.5" width="14" height="9.5" rx="1.8" />
      <path d="M8 10.5V7.8a4 4 0 0 1 8 0v2.7" />
    </Base>
  );
}

/** Offenes Schloss (nicht Ende-zu-Ende verschlüsselt, Hinweis im Raumkopf): der Bügel hängt seitlich
 * offen, statt den Körper zu schließen – anders als IconLock, nicht nur optisch leicht variiert. */
export function IconLockOpen(props: IconProps) {
  return (
    <Base {...props}>
      <rect x="5" y="10.5" width="14" height="9.5" rx="1.8" />
      <path d="M8 10.5V7.8a4 4 0 0 1 7.3-2.3" />
    </Base>
  );
}

/** Warnung (Dreieck mit Ausrufezeichen), M2 S2: Platzhalter „Konnte nicht entschlüsselt werden“. */
export function IconWarning(props: IconProps) {
  return (
    <Base {...props}>
      <path d="M12 4.5 3.3 19.5h17.4L12 4.5Z" />
      <path d="M12 10v4.2" />
      <path d="M12 17.1v.1" />
    </Base>
  );
}
