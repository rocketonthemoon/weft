// Entry of weft's live interface: the page that the desktop shell opens.
import "@fontsource-variable/jetbrains-mono";
import "./live.css";
import "./icons.css";
import { mount } from "svelte";
import Live from "./Live.svelte";
import { openAway } from "./away.ts";

for (const press of ["click", "auxclick"] as const) addEventListener(press, (e) => {
  const a = e.target instanceof Element && e.button < 2 ? e.target.closest<HTMLAnchorElement>("a[target=_blank]") : null;
  if (a && !e.defaultPrevented && openAway(a.href)) e.preventDefault();
});

mount(Live, { target: document.getElementById("app")! });
