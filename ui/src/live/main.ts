// Entry of weft's live interface: the page that the desktop shell opens.
import "@vscode/codicons/dist/codicon.css";
import "@fontsource-variable/jetbrains-mono";
import "./live.css";
import "./icons.css";
import { mount } from "svelte";
import Live from "./Live.svelte";

mount(Live, { target: document.getElementById("app")! });
