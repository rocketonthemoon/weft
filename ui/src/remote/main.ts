// Entry point of weft remote PWA.
import "@fontsource-variable/jetbrains-mono";
import "./remote.css";
import "../live/icons.css";
import { mount } from "svelte";
import App from "./App.svelte";

mount(App, { target: document.getElementById("app")! });

if ("serviceWorker" in navigator) {
  const isLocal = location.hostname === "localhost" || location.hostname === "127.0.0.1" || location.hostname === "[::1]";
  if (location.protocol === "https:" || isLocal) {
    navigator.serviceWorker.addEventListener("controllerchange", () => void tell());
    // A page that was just opened is the new one already. Only one that stayed open is told.
    const mine = document.querySelector<HTMLScriptElement>('script[type="module"][src]')?.getAttribute("src") ?? "";
    const tell = async () => {
      const page = await fetch("/remote.html", { cache: "no-store" }).then((r) => (r.ok ? r.text() : ""), () => "");
      if (page && mine && !page.includes(mine)) window.dispatchEvent(new CustomEvent("weft-sw-update"));
    };
    // weft was away and is back: it may be a new one.
    window.addEventListener("weft-back", () => void navigator.serviceWorker.getRegistration().then((r) => r?.update()).catch(() => {}));
    window.addEventListener("load", () => {
      navigator.serviceWorker
        .register("/sw.js", { scope: "/" })
        .catch(() => {
          // Non-fatal: app functions fully without SW offline shell.
        });
    });
  }
}
