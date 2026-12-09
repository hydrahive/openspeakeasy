// Renderer-Skript des Setup-Fensters. Läuft mit contextIsolation/sandbox, kein Node-Zugriff;
// die einzige Brücke zum Hauptprozess ist window.desktopSetup (siehe src/main/setupPreload.ts).
(function () {
  "use strict";
  var form = document.getElementById("form");
  var input = document.getElementById("address");
  var status = document.getElementById("status");
  var button = form.querySelector("button");

  form.addEventListener("submit", function (event) {
    event.preventDefault();
    var value = input.value;
    button.disabled = true;
    status.textContent = "Prüfe Erreichbarkeit…";
    window.desktopSetup
      .setServerAddress(value)
      .then(function (result) {
        if (result.ok) {
          status.textContent = "Verbunden.";
        } else {
          status.textContent = result.reason;
          button.disabled = false;
        }
      })
      .catch(function () {
        status.textContent = "Unerwarteter Fehler. Bitte erneut versuchen.";
        button.disabled = false;
      });
  });
})();
