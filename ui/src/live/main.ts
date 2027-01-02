// Entry of weft's live interface: the page that the desktop shell opens.
import "@fontsource-variable/jetbrains-mono";
import "./live.css";
import "./icons.css";
import { mount } from "svelte";
import Live from "./Live.svelte";
import { shell } from "./api.ts";

// A link of weft's own opens in the person's browser, where they are signed in. One to an app on this computer opens in a window of weft.
addEventListener("click", (e) => {
  const a = e.target instanceof Element ? e.target.closest<HTMLAnchorElement>("a[target=_blank]") : null;
  if (!a || e.defaultPrevented || a.protocol !== "https:" || !shell?.openWeb) return;
  e.preventDefault();
  void shell.openWeb(a.href);
});

mount(Live, { target: document.getElementById("app")! });
