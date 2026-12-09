// Minimaler Preload für das Setup-Fenster (Festlegung Punkt 2: "falls doch, minimal, über
// contextBridge"). Das einzige, was das Setup-Fenster vom Hauptprozess braucht: die
// Adresse prüfen und speichern lassen. Kein Zugriff auf Node-APIs im Renderer.

import { contextBridge, ipcRenderer } from "electron";

contextBridge.exposeInMainWorld("desktopSetup", {
  setServerAddress: (input: string): Promise<{ ok: true } | { ok: false; reason: string }> =>
    ipcRenderer.invoke("desktop:set-server-address", input),
});
