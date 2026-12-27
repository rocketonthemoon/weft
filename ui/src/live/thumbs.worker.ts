// Makes the small pictures of the list of images, away from the window's own work.
const HIGH = 84; // twice what the list shows, for sharp screens
const AT_ONCE = 3;
let going = 0;
const wait: string[] = [];

/** The picture in its own size. A decoder that reads from memory comes first: a blob would be kept by the main program too. */
async function open(from: string): Promise<{ picture: CanvasImageSource; width: number; height: number; close: () => void }> {
  const r = await fetch(from);
  if (!r.ok) throw new Error(String(r.status));
  const type = (r.headers.get("Content-Type") ?? "").split(";")[0];
  const data = await r.arrayBuffer();
  // Photos can say that they lie on their side. Only the other way is sure to turn them.
  if (type !== "image/jpeg" && typeof ImageDecoder !== "undefined" && (await ImageDecoder.isTypeSupported(type))) {
    const d = new ImageDecoder({ type, data });
    const { image } = await d.decode();
    return { picture: image, width: image.displayWidth, height: image.displayHeight, close: () => { image.close(); d.close(); } };
  }
  const all = await createImageBitmap(new Blob([data], { type }));
  return { picture: all, width: all.width, height: all.height, close: () => all.close() };
}

async function next() {
  if (going >= AT_ONCE || !wait.length) return;
  const from = wait.pop()!; // the last one asked for is in sight
  going++;
  try {
    const { picture, width, height, close } = await open(new URL(from, location.origin).href);
    const by = HIGH / Math.max(width, height);
    if (by >= 1) { close(); postMessage({ from, width, height }); } // it is small already
    else {
      const to = new OffscreenCanvas(Math.max(1, Math.round(width * by)), Math.max(1, Math.round(height * by)));
      const x = to.getContext("2d")!;
      x.imageSmoothingQuality = "high";
      x.drawImage(picture, 0, 0, to.width, to.height);
      close();
      postMessage({ from, width, height, small: await to.convertToBlob({ type: "image/webp", quality: 0.9 }) });
    }
  } catch {
    postMessage({ from }); // the list shows the picture itself, or that it can't be shown
  }
  going--;
  next();
}

onmessage = (e: MessageEvent<{ from?: string; drop?: string }>) => {
  const { from, drop } = e.data;
  if (from) { wait.push(from); next(); }
  const i = drop ? wait.indexOf(drop) : -1;
  if (i >= 0) wait.splice(i, 1);
};
