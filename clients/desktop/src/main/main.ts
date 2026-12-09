// Electron-Hauptprozess (Festlegung Punkte 1-3): lädt den Web-Client des eingetragenen Servers in
// einem gehärteten Fenster. Verdrahtet nur die reinen Entscheidungsfunktionen aus serverAddress.ts,
// originGuard.ts, permissions.ts und config.ts mit den Electron-APIs — enthält selbst möglichst
// wenig Logik, damit das Prüfbare (oben) von der Verdrahtung (hier) getrennt bleibt.

import { app, BrowserWindow, Menu, ipcMain, session, shell } from "electron";
import { join } from "node:path";
import { DesktopConfig, loadConfig, saveConfig } from "./config";
import { checkHealthz } from "./healthCheck";
import { decideNavigation } from "./originGuard";
import { decidePermission } from "./permissions";
import { parseServerAddress } from "./serverAddress";

const CONFIG_FILE_NAME = "config.json";

function configPath(): string {
  return join(app.getPath("userData"), CONFIG_FILE_NAME);
}

/**
 * Pfad zu setup.html: im Paket liegt der "setup"-Ordner über `extraResources` neben dem
 * Programmverzeichnis (process.resourcesPath), in der Entwicklung (unverpackt) relativ zum
 * Projektordner (zwei Ebenen über dist/main).
 */
function setupHtmlPath(): string {
  if (app.isPackaged) {
    return join(process.resourcesPath, "setup", "setup.html");
  }
  return join(__dirname, "..", "..", "setup", "setup.html");
}

let currentConfig: DesktopConfig;
let mainWindow: BrowserWindow | null = null;
let setupWindow: BrowserWindow | null = null;

/** Gehärtete Grundeinstellungen für jedes Fenster dieser App (Festlegung Punkt 2). */
function hardenedWebPreferences() {
  return {
    contextIsolation: true,
    sandbox: true,
    nodeIntegration: false,
  };
}

function openSetupWindow(): void {
  if (setupWindow) {
    setupWindow.focus();
    return;
  }
  setupWindow = new BrowserWindow({
    width: 480,
    height: 360,
    resizable: false,
    title: "OpenSpeakeasy – Serveradresse",
    webPreferences: {
      ...hardenedWebPreferences(),
      preload: join(__dirname, "setupPreload.js"),
    },
  });
  setupWindow.setMenuBarVisibility(false);
  void setupWindow.loadFile(setupHtmlPath());
  setupWindow.on("closed", () => {
    setupWindow = null;
  });
}

function applyWindowGuards(win: BrowserWindow, serverOrigin: string): void {
  win.webContents.on("will-navigate", (event, url) => {
    const decision = decideNavigation(url, serverOrigin);
    if (decision === "allow") return;
    event.preventDefault();
    if (decision === "open-external") void shell.openExternal(url);
  });
  win.webContents.setWindowOpenHandler(({ url }) => {
    const decision = decideNavigation(url, serverOrigin);
    if (decision === "open-external") void shell.openExternal(url);
    return { action: "deny" };
  });
}

function openMainWindow(serverOrigin: string): void {
  const { width, height } = currentConfig.windowSize;
  mainWindow = new BrowserWindow({
    width,
    height,
    title: "OpenSpeakeasy",
    webPreferences: { ...hardenedWebPreferences() },
  });
  applyWindowGuards(mainWindow, serverOrigin);
  mainWindow.on("resize", () => {
    if (!mainWindow) return;
    const size = mainWindow.getSize();
    const w = size[0] ?? currentConfig.windowSize.width;
    const h = size[1] ?? currentConfig.windowSize.height;
    currentConfig = { ...currentConfig, windowSize: { width: w, height: h } };
    saveConfig(configPath(), currentConfig);
  });
  mainWindow.on("closed", () => {
    mainWindow = null;
  });
  void mainWindow.loadURL(serverOrigin);
  buildMenu(serverOrigin);
}

function buildMenu(serverOrigin: string): void {
  const template: Electron.MenuItemConstructorOptions[] = [
    {
      label: "Datei",
      submenu: [
        {
          label: "Server wechseln…",
          click: () => {
            mainWindow?.close();
            openSetupWindow();
          },
        },
        { type: "separator" },
        { role: "quit" },
      ],
    },
    { label: "Bearbeiten", submenu: [{ role: "copy" }, { role: "paste" }, { role: "selectAll" }] },
  ];
  void serverOrigin;
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

function setupPermissionHandler(serverOrigin: string): void {
  session.defaultSession.setPermissionRequestHandler((_webContents, permission, callback, details) => {
    const requestingOrigin = details.requestingUrl ? new URL(details.requestingUrl).origin : "";
    const mediaTypes = "mediaTypes" in details ? (details.mediaTypes ?? []) : [];
    callback(decidePermission(permission, requestingOrigin, serverOrigin, mediaTypes));
  });
}

async function start(): Promise<void> {
  currentConfig = loadConfig(configPath());
  if (currentConfig.serverOrigin) {
    setupPermissionHandler(currentConfig.serverOrigin);
    openMainWindow(currentConfig.serverOrigin);
  } else {
    openSetupWindow();
  }
}

/**
 * Für das Setup-Fenster: prüft und speichert eine neue Serveradresse. Exportiert für den
 * Preload/IPC-Aufruf aus setup.html (siehe setup/preload.ts).
 */
export async function trySetServerAddress(
  input: string,
): Promise<{ ok: true } | { ok: false; reason: string }> {
  const parsed = parseServerAddress(input);
  if (!parsed.ok) return { ok: false, reason: parsed.reason };
  const health = await checkHealthz(parsed.origin, async (url) => {
    const res = await fetch(url, { signal: AbortSignal.timeout(8000) }); // nicht ewig hängen
    return { ok: res.ok, status: res.status };
  });
  if (!health.reachable) return { ok: false, reason: health.reason ?? "Server nicht erreichbar." };
  currentConfig = { ...currentConfig, serverOrigin: parsed.origin };
  saveConfig(configPath(), currentConfig);
  setupPermissionHandler(parsed.origin);
  setupWindow?.close();
  openMainWindow(parsed.origin);
  return { ok: true };
}

ipcMain.handle("desktop:set-server-address", (_event, input: string) => trySetServerAddress(input));

// Windows: ohne AppUserModelId zeigt das System keine Benachrichtigungen (gleich der appId im Paket).
app.setAppUserModelId("org.openspeakeasy.desktop");

// Nur eine Instanz: ein zweiter Start holt das vorhandene Fenster nach vorn.
if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on("second-instance", () => {
    const win = mainWindow ?? setupWindow;
    if (!win) return;
    if (win.isMinimized()) win.restore();
    win.focus();
  });
  app.whenReady().then(start);
}
