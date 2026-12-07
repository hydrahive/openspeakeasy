import { afterEach } from "vitest";
import { cleanup } from "@testing-library/react";
// jsdom hat kein IndexedDB; die stille Geräteregistrierung (M2 Scheibe 1, App.tsx) braucht es ab dem ersten
// erfolgreichen Login in jedem Test, der die App rendert (nicht nur in den E2E-eigenen Tests).
import "fake-indexeddb/auto";

afterEach(() => cleanup());
