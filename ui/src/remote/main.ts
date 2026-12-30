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
    const hadController = !!navigator.serviceWorker.controller;
    navigator.serviceWorker.addEventListener("controllerchange", () => {
      if (hadController) {
        window.dispatchEvent(new CustomEvent("weft-sw-update"));
      }
    });
    window.addEventListener("load", () => {
      navigator.serviceWorker
        .register("/sw.js", { scope: "/" })
        .catch(() => {
          // Non-fatal: app functions fully without SW offline shell.
        });
    });
  }
}
