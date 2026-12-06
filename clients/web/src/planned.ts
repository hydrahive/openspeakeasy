/** Statische Liste geplanter, noch nicht gebauter Funktionen (Entscheidung des Auftraggebers vom
 * 2026-12-06, siehe _work/ui-umbau2/ergaenzung-geplante-funktionen.md): wird in der Seitenleiste und der
 * Server-Leiste wie in der Vorschau (_work/gui-demo/index.html) gedämpft mit Meilenstein-Schild gezeigt,
 * damit Screenshots an die Community eine Vorstellung vom Plan geben. Nichts hier ist eine Attrappe einer
 * Funktion: ein Klick zeigt nur einen Hinweis, es gibt keine Navigation und keine erfundenen Live-Daten
 * (z. B. keine Teilnehmer unter den Sprachkanälen). Föderation ("gemeinsam-mit-beta", M8) ist auf
 * Entscheidung des Auftraggebers gestrichen und taucht hier bewusst nicht auf. */

/** Schlüssel des Symbols je geplantem Eintrag (siehe src/icons/Icons.tsx für die Zeichnung selbst). Ein
 * String-Schlüssel statt direkt der Komponente hält diese Datei frei von JSX/React-Importen. */
export type PlannedIcon = "forum" | "voice" | "screen" | "editor" | "assist" | "moderation";

export interface PlannedChannel {
  id: string;
  /** "Räume" reiht sich in die bestehende Kategorie der echten Texträume ein (wie "hilfe (Forum)" in der
   * Vorschau unter derselben Kategorie wie der echte Raum "allgemein" steht); die übrigen Namen sind
   * eigene, neue Kategorien, die es im Client noch nicht gibt. */
  cat: "Räume" | "Sprache" | "Zusammenarbeit" | "Verwaltung";
  icon: PlannedIcon;
  name: string;
  milestone: number;
  hint: string;
}

/** Kanäle, die in der Seitenleiste zwischen bzw. nach den echten Kategorien erscheinen. Reihenfolge
 * entspricht der Vorgabe: zuerst der Forum-Eintrag bei den Räumen, dann Sprache, Zusammenarbeit,
 * Verwaltung. */
export const PLANNED_CHANNELS: PlannedChannel[] = [
  { id: "plan-forum", cat: "Räume", icon: "forum", name: "hilfe (Forum)", milestone: 4, hint: "Forum, Suche, „gelöst“-Markierung" },
  { id: "plan-voice-hilfe", cat: "Sprache", icon: "voice", name: "Hilfe", milestone: 3, hint: "Sprachkanäle, Push-to-Talk, Konferenz" },
  { id: "plan-voice-lounge", cat: "Sprache", icon: "voice", name: "Lounge", milestone: 3, hint: "Sprachkanäle, Push-to-Talk, Konferenz" },
  { id: "plan-share", cat: "Zusammenarbeit", icon: "screen", name: "Bildschirm teilen", milestone: 4, hint: "Bildschirmfreigabe mit Markierungen" },
  { id: "plan-editor", cat: "Zusammenarbeit", icon: "editor", name: "Gemeinsamer Editor", milestone: 5, hint: "Gemeinsamer Editor mit Cursorn" },
  { id: "plan-assist", cat: "Zusammenarbeit", icon: "assist", name: "Fernhilfe", milestone: 6, hint: "Desktop-Client und Fernhilfe-Helfer" },
  { id: "plan-mod", cat: "Verwaltung", icon: "moderation", name: "Moderation & Bots", milestone: 4, hint: "Moderation und Bots" },
];

/** Zweite Server-Kachel und "+"-Kachel in der Server-Leiste (M7: mehrere Serverkonten in einem Client). */
export const PLANNED_SERVER_MILESTONE = 7;

export function plannedHint(milestone: number, text: string): string {
  return `Kommt mit Meilenstein M${milestone} (${text}). Noch nicht gebaut.`;
}

const STORAGE_KEY = "speakeasy.showPlanned";

/** Schalter „Geplante Funktionen anzeigen“ im Zahnrad-Menü. Voreinstellung: an. Gespeichert in
 * localStorage, damit die Wahl über Neuladen hinweg erhalten bleibt. */
export function loadShowPlanned(): boolean {
  try {
    const v = window.localStorage.getItem(STORAGE_KEY);
    return v === null ? true : v === "1";
  } catch {
    return true;
  }
}

export function saveShowPlanned(show: boolean): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, show ? "1" : "0");
  } catch {
    // localStorage kann fehlen (z. B. privater Modus mit Sperre) – dann bleibt die Voreinstellung aktiv.
  }
}
