// Entry of weft's live interface: the page that the desktop shell opens.
import "@vscode/codicons/dist/codicon.css";
import "./live.css";
import { mount } from "svelte";
import Live from "./Live.svelte";

mount(Live, { target: document.getElementById("app")! });
