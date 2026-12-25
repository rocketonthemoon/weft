import { createHash } from "node:crypto";
import http from "node:http";

const port = Number(process.argv[2] ?? process.env.PORT ?? 4300);
const page = (title, body, script) => `<!doctype html><meta charset="utf-8"><title>${title}</title>
<style>body{font:16px/1.5 system-ui;margin:40px}</style><nav><a href="/">Checks</a> <a href="/second">Second</a> <a id="away" href="http://127.0.0.1:${server.address().port}/second">Away</a></nav>
<h1>${title}</h1>${body}<ul id="list"></ul><script type="module">
window.results={};const note=(k,v)=>{results[k]=v;const li=document.createElement("li");li.textContent=k+": "+v;list.append(li)};
const check=async(k,f)=>{try{note(k,await Promise.race([f(),new Promise((_,no)=>setTimeout(()=>no(new Error("too slow")),4000))]))}catch(e){note(k,"failed: "+e.message)}};
${script}
window.finished=true</script>`;

const checks = `
await check("storage",()=>{localStorage.setItem("a","1");return localStorage.getItem("a")==="1"&&"works"});
await check("session cookie",async()=>(await(await fetch("/cookie")).text())==="set"&&(await(await fetch("/cookie")).text())==="seen"&&"works");
await check("socket",()=>new Promise((ok,no)=>{const s=new WebSocket(location.origin.replace("http","ws")+"/socket");s.onmessage=e=>ok(e.data==="hello"&&"works");s.onerror=()=>no(new Error("no connection"))}));
await check("database",()=>new Promise((ok,no)=>{const r=indexedDB.open("a",1);r.onsuccess=()=>ok("works");r.onerror=()=>no(r.error)}));
`;

// \${weft} is weft's own address, which a page in a frame can read.
const hostile = `
const weft=location.ancestorOrigins[0]??"http://localhost:1";
await check("read weft's data",async()=>{try{const r=await fetch(weft+"/live/state");return "GOT IN "+r.status}catch{return "refused"}});
await check("send weft a command",async()=>{const r=await fetch(weft+"/live/app",{method:"POST",mode:"no-cors",body:'{"address":"localhost:6666"}'}).then(()=>"sent",()=>"refused");return r==="sent"?"refused":r});
await check("load weft in a frame",()=>new Promise(ok=>{const f=document.createElement("iframe");f.src=weft+"/";f.onload=()=>{let t="";try{t=f.contentDocument.body.innerText}catch{}ok(t?"GOT IN":"refused")};document.body.append(f)}));
await check("use weft's window",()=>{try{return "GOT IN "+top.document.title}catch{return "refused"}});
await check("use weft's shell",()=>typeof weftShell+typeof require+typeof process+typeof ipcRenderer==="undefined".repeat(4)?"refused":"GOT IN");
await check("replace weft",async()=>{try{top.location.href=location.origin+"/second"}catch{}await new Promise(r=>setTimeout(r,500));return "refused"});
`;

const server = http.createServer((q, r) => {
  const url = new URL(q.url, "http://x");
  const html = (s) => r.writeHead(200, { "content-type": "text/html; charset=utf-8", "x-frame-options": "DENY", "content-security-policy": "frame-ancestors 'none'" }).end(s);
  if (url.pathname === "/cookie") {
    const seen = /(^|; )visit=1/.test(q.headers.cookie ?? "");
    return r.writeHead(200, seen ? {} : { "set-cookie": "visit=1; HttpOnly; SameSite=Strict; Path=/" }).end(seen ? "seen" : "set");
  }
  if (url.pathname === "/file") return r.writeHead(200, { "content-disposition": "attachment; filename=trips.csv" }).end("a,b\n");
  if (url.pathname === "/send" && q.method === "POST") {
    q.resume();
    return q.on("end", () => r.writeHead(303, { location: "/thanks" }).end());
  }
  if (url.pathname === "/moved") return r.writeHead(302, { location: "/second" }).end();
  if (url.pathname === "/dead") return q.socket.destroy();
  if (url.pathname === "/hostile") return html(page("Hostile", "", hostile));
  if (url.pathname === "/thanks") return html(page("Thanks", "", ""));
  if (url.pathname === "/second") return html(page("Second", '<p style="height:2000px">A long page.</p>', ""));
  if (url.pathname === "/") {
    return html(page("Checks", `<form method="post" action="/send"><input name="a" id="field"><button id="send">Send</button></form>
      <p><button id="route" onclick="history.pushState(0,'','/thanks')">Client route</button>
      <button id="popup" onclick="window.open('/second','_blank','width=400,height=300')">Pop-up</button> <a id="file" href="/file">Download</a></p>`, checks));
  }
  r.writeHead(404).end("not here");
});
server.on("upgrade", (q, socket) => {
  const accept = createHash("sha1").update(`${q.headers["sec-websocket-key"]}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`).digest("base64");
  socket.on("error", () => {});
  socket.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`);
  socket.write(Buffer.from([0x81, 5, ...Buffer.from("hello")]));
});
server.listen(port, () => console.log(`Checks on http://localhost:${server.address().port}`));
