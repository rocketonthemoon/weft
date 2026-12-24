/** The codicon of a file, by its name. It is the same one wherever the file is named. */
export const fileIcon = (path: string) =>
  /\.weft$/i.test(path) ? "symbol-color" : /\.(png|jpe?g|gif|svg|webp|ico|avif)$/i.test(path) ? "file-media" : /\.(md|txt)$/i.test(path) ? "file" : "file-code";

/** Puts the keyboard into a field that a click brought. autofocus leaves it on the button that was clicked. */
export const focused = (node: HTMLElement) => node.focus();
