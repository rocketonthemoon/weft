({
state:{p3api:0},
vars:(s,v,set,self)=>{
  // arr is shared by the drag screenshot, so positions change there. The all-pages view has no dock, so it fills
  // the editor from the tab strip (70) to the panel, less 24. Zoom steps of 1/40 keep a 640x440 page on whole pixels.
  if(!self.p3arr){ const a=self.arr; self.p3arr=true; self.arr=(k,at,b0,W,H)=>{
    const all=at==='all',b=all?{...b0,t:78,b:H-24}:b0,p=a.call(self,k,at,b,W,H),z=Math.floor(p.s*40+1e-6)/40,cx=(b.l+b.r)/2,cy=(b.t+b.b)/2;
    const x=cx+(p.x-cx)*z/p.s,y=cy+(p.y-cy)*z/p.s,far=(d)=>all?0:Math.sign(Math.round(d))*40; // one page open: the others wait fully out of view
    return {...p,s:z,x:Math.round(x+far(x-cx)-320*z)+320*z,y:Math.round(y+far(y-cy)-220*z)+220*z}; }; }
  const starting=s.step===2,web=s.step>2,W=v.root.width,H=v.root.height-22-(v.live&&s.sheet?196:0),b=self.box(W,H,s),o={};
  for(const k of ['home','trips','detail','pay']){ const p=self.arr(k,s.at,b,W,H);
    o['p_'+k]={...v['p_'+k],opacity:1,visibility:'visible',pointerEvents:web?'auto':'none',transform:`translate3d(${p.x-320}px,${p.y-220}px,0) scale(${p.s})`,'--p3k':1/p.s,transition:'transform .75s cubic-bezier(.3,0,.1,1),--p3k .75s cubic-bezier(.3,0,.1,1)'}; }
  // Each start gets its own number, so an old "ready" never shows on the next start.
  if(starting&&!self.p3t){ const n=self.p3n=(self.p3n||0)+1; self.p3t=setTimeout(()=>self.setState({p3api:n}),600); }
  if(!starting&&self.p3t){ clearTimeout(self.p3t); self.p3t=0; }
  const api=web||(starting&&s.p3api===self.p3n),y=(x)=>x?'y':'n';
  return {...o,p3live:y(web),p3busy:y(starting),p3drag:y(s.drag),p3api:y(api),p3web:y(web),
    p3apiT:api?'Ready on :8080':'Starting',p3webT:web?'Ready on localhost:3001':'Starting',p3cmd0:(s.p2cmd||[])[0]||'go run ./cmd/api',p3cmd1:(s.p2cmd||[])[1]||'pnpm dev',p3next:web?'Opening 4 pages':'4 pages open when both are ready',
    p3runS:{left:(264+W-304)/2,bottom:v.root.height-H+16},
    p3stop:()=>{ clearTimeout(self.t); self.setState({step:1,sheet:false,draft:'Run it and show me every page'}); }};
}
})
