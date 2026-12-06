/** Dünne Re-Export-Datei: der eigentliche Inhalt steht zerlegt in ./rooms/ (nach Zuständigkeit),
 * damit Importe wie `from "./pages/Rooms"` (z. B. in App.tsx) unverändert bleiben. */
export { RoomList, Sidebar } from "./rooms/Sidebar";
export { RoomView } from "./rooms/RoomView";
export { MembersColumn, MemberPanel } from "./rooms/Members";
