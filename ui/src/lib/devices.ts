// Artboard sizes, as design tools offer them. Phones and tablets are Chrome DevTools' device presets (CSS pixels,
// portrait; front_end/models/emulation/EmulatedDevices.ts) plus a few older iPads; watches are Apple's pixel sizes at
// 2x and the Wear OS round emulators; Macs use their default "looks like" resolution. Then TVs, then fixed formats:
// social posts, slides and print pages (at 96 px per inch). The Screen section resizes an artboard to one, or previews a screen artboard at a device's width.
export type Device = { name: string, w: number, h: number };
export type DeviceGroup = { group: string, screen: boolean, devices: Device[] };

export const DEVICES: DeviceGroup[] = [
  { group: "Watch", screen: true, devices: [
    { name: "Apple Watch Ultra 2", w: 205, h: 251 },
    { name: "Apple Watch Series 10 46mm", w: 208, h: 248 },
    { name: "Apple Watch Series 10 42mm", w: 187, h: 223 },
    { name: "Apple Watch SE 44mm", w: 184, h: 224 },
    { name: "Apple Watch SE 40mm", w: 162, h: 197 },
    { name: "Wear OS large round", w: 227, h: 227 },
    { name: "Wear OS small round", w: 192, h: 192 },
  ] },
  { group: "Phone", screen: true, devices: [
    { name: "iPhone 16 Pro Max", w: 440, h: 956 },
    { name: "iPhone 16 Pro", w: 402, h: 874 },
    { name: "iPhone 16 / 15 / 15 Pro", w: 393, h: 852 },
    { name: "iPhone 16 Plus / 15 Pro Max", w: 430, h: 932 },
    { name: "iPhone 14 Plus", w: 428, h: 926 },
    { name: "iPhone 16e / 14 / 12 Pro", w: 390, h: 844 },
    { name: "iPhone XR", w: 414, h: 896 },
    { name: "iPhone SE", w: 375, h: 667 },
    { name: "Pixel 9 / 10", w: 412, h: 924 },
    { name: "Pixel 9 Pro", w: 427, h: 952 },
    { name: "Pixel 9 Pro XL / 8 Pro", w: 448, h: 997 },
    { name: "Pixel 7 / 8 / 8a", w: 412, h: 915 },
    { name: "Samsung Galaxy S20 Ultra", w: 412, h: 915 },
    { name: "Samsung Galaxy A51/71", w: 412, h: 914 },
    { name: "Samsung Galaxy A55", w: 360, h: 800 },
    { name: "Samsung Galaxy S8+", w: 360, h: 740 },
    { name: "Galaxy Z Fold 6", w: 412, h: 968 },
    { name: "Galaxy Z Fold 5", w: 344, h: 882 },
    { name: "Pixel 9 Pro Fold", w: 412, h: 922 },
    { name: "Surface Duo", w: 540, h: 720 },
  ] },
  { group: "Tablet", screen: true, devices: [
    { name: "iPad Mini", w: 768, h: 1024 },
    { name: "iPad Air 11\"", w: 820, h: 1180 },
    { name: "iPad Pro 11\" (M4)", w: 834, h: 1210 },
    { name: "iPad Pro 11\" (earlier)", w: 834, h: 1194 },
    { name: "iPad Pro 13\" (M4)", w: 1032, h: 1376 },
    { name: "iPad Pro 12.9\" (earlier)", w: 1024, h: 1366 },
    { name: "Surface Pro 10", w: 960, h: 1440 },
    { name: "Surface Pro 7", w: 912, h: 1368 },
    { name: "Galaxy Tab S4", w: 712, h: 1138 },
    { name: "Asus Zenbook Fold", w: 853, h: 1280 },
    { name: "Nest Hub", w: 1024, h: 600 },
    { name: "Nest Hub Max", w: 1280, h: 800 },
  ] },
  { group: "Desktop", screen: true, devices: [
    { name: "MacBook Air 13\"", w: 1470, h: 956 },
    { name: "MacBook Pro 14\"", w: 1512, h: 982 },
    { name: "MacBook Pro 16\"", w: 1728, h: 1117 },
    { name: "iMac 24\"", w: 2240, h: 1260 },
    { name: "Laptop", w: 1280, h: 800 },
    { name: "Laptop L", w: 1440, h: 900 },
    { name: "Desktop HD", w: 1366, h: 768 },
    { name: "Desktop Full HD", w: 1920, h: 1080 },
    { name: "Desktop 2K", w: 2560, h: 1440 },
  ] },
  { group: "TV", screen: true, devices: [
    { name: "TV 720p", w: 1280, h: 720 },
    { name: "TV 1080p / Apple TV", w: 1920, h: 1080 },
    { name: "TV 4K", w: 3840, h: 2160 },
    { name: "Android TV", w: 960, h: 540 },
  ] },
  { group: "Social", screen: false, devices: [
    { name: "Instagram post", w: 1080, h: 1080 },
    { name: "Instagram portrait", w: 1080, h: 1350 },
    { name: "Instagram / TikTok story", w: 1080, h: 1920 },
    { name: "X post (16:9)", w: 1600, h: 900 },
    { name: "LinkedIn post", w: 1200, h: 1200 },
    { name: "LinkedIn link image", w: 1200, h: 627 },
    { name: "Facebook cover", w: 820, h: 312 },
    { name: "YouTube thumbnail", w: 1280, h: 720 },
    { name: "Open Graph image", w: 1200, h: 630 },
  ] },
  { group: "Slides", screen: false, devices: [
    { name: "Presentation 16:9", w: 1920, h: 1080 },
    { name: "Presentation 4:3", w: 1024, h: 768 },
  ] },
  { group: "Print", screen: false, devices: [
    { name: "A4", w: 794, h: 1123 },
    { name: "A5", w: 559, h: 794 },
    { name: "A3", w: 1123, h: 1587 },
    { name: "US Letter", w: 816, h: 1056 },
    { name: "US Legal", w: 816, h: 1344 },
    { name: "Business card", w: 336, h: 192 },
  ] },
];

/** The device an artboard's size matches, in either orientation; null when none does. */
export function matchDevice(w: number, h: number): { device: Device, landscape: boolean } | null {
  for (const g of DEVICES) for (const d of g.devices) {
    if (d.w === w && d.h === h) return { device: d, landscape: false };
    if (d.w === h && d.h === w) return { device: d, landscape: true };
  }
  return null;
}

/** Distinct screen widths to preview at, smallest first, each with the devices that have it. */
export function previewWidths(): { w: number, names: string[] }[] {
  const by = new Map<number, string[]>();
  for (const g of DEVICES) if (g.screen) for (const d of g.devices) by.set(d.w, [...(by.get(d.w) || []), d.name]);
  return [...by.entries()].sort((a, b) => a[0] - b[0]).map(([w, names]) => ({ w, names }));
}
