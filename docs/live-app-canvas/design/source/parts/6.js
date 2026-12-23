({ state:{ p6Shot:false, p6Res:null, p6Crop:null, p6Miss:false, p6Menu:null, p6At:null, p6Men:[], p6Img:'', p6Que:[], p6Perm:'accept', p6Model:'Opus', p6Follow:false, p6PlanX:true, p6EdX:false },
vars:(s,v,set,self)=>{
  const ks=['home','trips','detail','pay'],PATH={home:'/',trips:'/trips',detail:'/trips/[id]',pay:'/checkout'};
  if(self.p6I===undefined) self.p6I=Boolean(s.sent&&s.mode==='ask');
  // the last answer stays reviewable until it is kept, undone or committed
  // the chat (part 7) runs the clock for an answer
  const m=self.p7,busy=Boolean(s.sent&&m&&(m.key!==s.asked||m.end.some(t=>t>Date.now())));
  const open=Boolean(s.sent&&!s.committed&&(s.p6Res===null||s.p6Res===undefined?self.p6I:s.p6Res)),bar=open&&!busy;
  const att=Boolean(v.cardOn&&(!s.sent||s.p6Shot));
  // where each page really sits on the canvas, read from the transform it is drawn with
  const cam=(k)=>{ const n=((v['p_'+k]||{}).transform||'').match(/-?[\d.]+(?:e-?\d+)?(?=px|\))/g).map(Number); return {x:n[0]+320,y:n[1]+220,s:n[n.length-1]}; };
  const cams=()=>ks.map(k=>({k,q:cam(k)}));
  // screen rectangle -> the page it covers most, cut to that page, in page pixels
  const crop=(r)=>{ let best=null,area=0; for(const {k,q} of cams()){ const l=q.x-320*q.s,t=q.y-220*q.s,x=Math.max(r.x,l),y=Math.max(r.y,t),w=Math.min(r.x+r.w,l+640*q.s)-x,h=Math.min(r.y+r.h,t+440*q.s)-y; if(w>0&&h>0&&w*h>area){ area=w*h; best={k,x:(x-l)/q.s,y:(y-t)/q.s,w:w/q.s,h:h/q.s,pw:w,ph:h}; } } return best; };
  const auto=s.auto?{k:'trips',x:24,y:168,w:592,h:84}:null, c=s.rect?(s.p6Crop||crop(s.rect)):auto;
  const o={ p6Rect:Boolean(s.drag||att), p6Live:s.drag?'y':'n', p6Att:att, p6Bar:bar, p6Busy:busy, p6Cut:'n' };
  if(!s.drag&&c){ // drawn from page pixels, so it stays on the element when the canvas moves
    const q=cam(c.k);
    o.rcS={left:q.x+(c.x-320)*q.s,top:q.y+(c.y-220)*q.s,width:c.w*q.s,height:c.h*q.s,transition:Date.now()-(self.dt||0)>300?['left','top','width','height'].map(p=>p+' .75s cubic-bezier(.3,0,.1,1)').join(','):'none'};
    const MW=259,MH=88,z=Math.max(Math.min(MW/c.w,MH/c.h,1.5),Math.min(1,20/Math.min(c.w,c.h))),w=Math.min(MW,c.w*z),h=Math.min(MH,c.h*z);
    o.thBox={width:w,height:h}; o.p6Cut=c.w*z>MW+1?'w':c.h*z>MH+1?'t':'n';
    o.thIn={...v.thIn,transform:`scale(${z}) translate(${-c.x}px,${-c.y}px)`};
    ks.forEach(k=>o['th_'+k]=k===c.k); o.where=PATH[c.k];
    // sure only when the crop sits on trip rows and nothing else
    const step=s.h+12,rows=[0,1,2].filter(i=>{ const t=176+i*step; return Math.min(c.y+c.h,t+s.h)-Math.max(c.y,t)>6; }),sure=c.k==='trips'&&rows.length>0&&c.y>=150&&c.x+c.w>40&&c.x<600;
    o.p6Sure=sure; o.p6Shot1=`Screenshot of ${PATH[c.k]}`; o.p6Src=sure?'TripRow, used 3 times on /trips':`${self.p7&&self.p7.agent||'Claude Code'} will find the source`; o.p6File='web/components/TripRow.tsx, line 14';
  }
  const ta=()=>document.querySelector('.p6-ta'), put=(x)=>self.setState(x);
  const focus=()=>setTimeout(()=>{ const e=ta(); if(e){ e.focus({preventScroll:true}); e.setSelectionRange(e.value.length,e.value.length); } },30);
  // one text box: what you typed survives taking or removing a screenshot
  const text=s.draft||s.note, off=!text.trim(), men=s.p6Men, que=s.p6Que;
  const NOSHOT={rect:null,auto:false,p6Shot:false,p6Crop:null}, CLEAR={note:'',draft:'',p6Men:[],p6Img:'',p6Miss:false,p6At:null,p6Menu:null};
  // hand the text to the agent; the canvas stays where it is unless Follow is on
  const fire=()=>{ if(m&&m.key===text) m.key=''; /* the same words again are still a new request */ s.note=text; s.draft=text; if(att) v.sendNote(); else { v.send(); put({at:s.at,rect:null,auto:false}); } put({...CLEAR,p6Shot:false,p6Res:true,p6Txt:!att}); };
  self.p6Fire=fire; self.p6Own=att?c:null;
  // a queued message goes through the text box for a moment, then your own text comes back
  const flush=(i)=>{ const x=self.state,item=x.p6Que[i]; if(!item) return; const own={note:x.draft||x.note,draft:x.draft||x.note,p6Men:x.p6Men,p6Img:x.p6Img},shot=self.p6Own?{rect:{x:0,y:0,w:99,h:99},p6Crop:self.p6Own,p6Shot:true,mode:'ask'}:null; self.p6P=false;
    put({...CLEAR,...NOSHOT,p6Que:x.p6Que.filter((_,j)=>j!==i),draft:item.t,note:item.t,p6Men:item.men,p6Img:item.img,...(item.crop?{rect:{x:0,y:0,w:99,h:99},p6Crop:item.crop,p6Shot:true,mode:'ask'}:{})});
    setTimeout(()=>{ self.p6Fire(); setTimeout(()=>put({...own,...(shot||{})}),40); },40); };
  if(busy) self.p6P=true;
  if(self.p6P&&!busy&&s.sent&&que.length&&!self.p6T){ const go=()=>{ self.p6T=setTimeout(()=>{ self.p6T=0; const x=self.state; if(x.drag) return go(); if(x.sent&&self.p6P) flush(0); },700); }; go(); }
  const send=()=>{ if(off) return; if(busy){ put({...CLEAR,...(att?{...NOSHOT,mode:'use'}:{}),p6Res:open,p6Que:[...que,{t:text.trim(),crop:att?c:null,men,img:s.p6Img}]}); } else fire(); focus(); };
  const edit=(i)=>{ const q=que[i]; put({note:q.t+(text?'\n'+text:''),draft:q.t+(text?'\n'+text:''),p6Que:que.filter((_,j)=>j!==i),p6Men:[...new Set([...men,...q.men])],p6Img:q.img||s.p6Img,...(q.crop&&!att?{rect:{x:0,y:0,w:99,h:99},p6Crop:q.crop,p6Shot:true,p6Res:open,mode:'ask'}:{})}); focus(); };
  for(const i of [0,1,2,3]){ const q=que[i]; o['p6q'+i]=Boolean(q); o['p6qt'+i]=q?q.t:''; o['p6qs'+i]=Boolean(q&&q.crop); o['p6qg'+i]=()=>{ flush(i); focus(); }; o['p6qe'+i]=()=>edit(i); o['p6qx'+i]=()=>{ put({p6Que:que.filter((_,j)=>j!==i)}); focus(); }; }

  // plan: part 7 keeps the time, six steps shown here as four
  const at=busy&&m.key===s.asked?Math.max(0,m.end.findIndex(t=>t>Date.now())):0, step4=[0,0,1,2,3,3][Math.min(5,at)], PL=['Find the trip row','Edit TripRow.tsx','Edit trips.go','Test and restart the API'],wait=busy&&at===4&&m.gate==='ask',ag=(m&&m.agent)||'Claude Code';
  o.p6Plan=busy&&(m.act===undefined||m.act===m.th); for(const i of [0,1,2,3]) o['p6s'+i]=i<step4?'y':i===step4?(wait?'wait':'now'):'n';
  o.p6PlanO=s.p6PlanX; o.p6PlanX=String(s.p6PlanX); o.p6PlanT=set({p6PlanX:!s.p6PlanX}); o.p6Now=wait?'Needs your approval':s.p6PlanX?'':PL[step4]; o.p6Did=`${step4} of 4`;
  o.p6Que=que.length>0; o.p6QueT=busy?(wait?'Sent after your approval':`Sent when ${ag} is done`):self.p6P?'Sending the next one':'Send when you are ready'; o.p6QueM=que.length>4; o.p6QueN=`and ${que.length-4} more`;
  // follow: go to the page and open the file that is being edited, once per file
  if(s.p6Follow&&busy&&at>0&&m.key===s.asked){ const f=at>2?'go':'tsx',id=m.end[0]+f; if(self.p6F!==id){ self.p6F=id; setTimeout(()=>put({at:'trips',sheet:true,tab:'code',p8file:f}),0); } }

  // edits waiting for review; part 9 keeps which file is done
  const k9=s.p9k&&s.p9k.f===s.asked?s.p9k:{}, left=[1,2].filter(i=>!k9[i]);
  o.p6Files=left.length===1?'1 file':'2 files'; o.p6Add='+'+left.length; o.p6EdO=s.p6EdX; o.p6EdX=String(s.p6EdX); o.p6EdT=set({p6EdX:!s.p6EdX}); o.p6Review=()=>v.tabGit();
  for(const i of [1,2]){ o['p6f'+i]=!k9[i]; o['p6o'+i]=()=>v['p9t'+i](); o['p6k'+i]=()=>{ v['p9yes_'+i](); }; o['p6r'+i]=()=>{ v.tabGit(); v['p9no_'+i](); }; }

  // context list: "@" for pages and files, "/" at the start for commands
  const ITEMS=[['home','/','p'],['trips','/trips','p'],['detail','/trips/[id]','p'],['pay','/checkout','p'],['tsx','TripRow.tsx web/components','f'],['go','trips.go api','f'],['pkg','package.json web','f'],['mk','Makefile','f'],['sel','TripRow selected element','s'],['cplan','/plan','c'],['crev','/review','c'],['cfol','/follow','c']];
  const isSel=v.eOn==='y',A=s.p6At,hits=A?ITEMS.filter(([k,n,g])=>(A.cmd?g==='c'&&(k!=='crev'||bar):g!=='c'&&(!A.g||g===A.g)&&(g!=='s'||isSel)&&!men.includes(k))&&n.toLowerCase().includes(A.q.toLowerCase())).map(x=>x[0]):[];
  const cur=hits.length?hits[Math.min(A.i||0,hits.length-1)]:null, list=Boolean(A&&(hits.length||!A.cmd));
  const strip=()=>text.slice(0,A.at)+text.slice(A.at+1+A.q.length);
  const pick=(k)=>{ const t=strip().replace(/ {2,}/g,' ').replace(/^ /,''); put({note:t,draft:t,p6At:null,...(k==='cplan'?{p6Perm:'plan'}:k==='cfol'?{p6Follow:!s.p6Follow}:k==='crev'?{}:{p6Men:[...men,k]})}); if(k==='crev') v.tabGit(); focus(); };
  const shutList=()=>{ if(A&&A.g){ const t=strip(); put({note:t,draft:t,p6At:null}); } else put({p6At:null}); };
  for(const [k] of ITEMS){ o['p6m_'+k]=men.includes(k); o['p6u_'+k]=()=>{ put({p6Men:men.filter(x=>x!==k)}); focus(); }; o['p6l_'+k]=hits.includes(k); o['p6c_'+k]=()=>pick(k); o['p6h_'+k]=k===cur?'y':'n'; o['p6a_'+k]=String(k===cur); }
  o.p6m_img=Boolean(s.p6Img); o.p6Img=s.p6Img; o.p6u_img=()=>{ put({p6Img:''}); focus(); };
  o.p6Ctx=att||men.length>0||Boolean(s.p6Img); o.p6SureA=Boolean(att&&o.p6Sure); o.p6List=list; o.p6None=list&&!hits.length; o.p6ListL=A&&A.cmd?'Commands':'Context'; o.p6Act=cur?'p6-o-'+cur:'';
  const type=(e)=>{ const t=e.target.value,p=e.target.selectionStart??t.length,b=t.slice(0,p),x=/(^|\s)@([^\s@]*)$/.exec(b),y=/^\/(\w*)$/.exec(b);
    put({note:t,draft:t,p6Miss:false,p6Menu:null,p6At:x?{at:p-x[2].length-1,q:x[2],i:0,g:A&&A.at===p-x[2].length-1?A.g:null}:y?{at:0,q:y[1],i:0,cmd:true}:null}); };
  const key=(e)=>{ if(e.nativeEvent?.isComposing) return;
    if(list){ const n=hits.length,d=e.key==='ArrowDown'?1:e.key==='ArrowUp'?-1:0; if(d&&n){ e.preventDefault(); const i=((A.i||0)+d+n)%n; put({p6At:{...A,i}}); setTimeout(()=>{ const x=document.getElementById('p6-o-'+hits[i]); if(x) x.scrollIntoView({block:'nearest'}); },20); return; }
      if((e.key==='Enter'||e.key==='Tab')&&cur&&!e.shiftKey){ e.preventDefault(); pick(cur); return; } if(e.key==='Escape'){ e.preventDefault(); shutList(); return; } }
    if(e.key==='Enter'&&!e.shiftKey){ e.preventDefault(); send(); } };

  // menus: one open at a time, a click elsewhere or Escape closes it
  if(!self.p6L){ self.p6L=true; document.addEventListener('pointerdown',(e)=>{ const x=self.state; if((x.p6Menu||x.p6At)&&!(e.target.closest&&e.target.closest('.p6-pop,.p6-pt,.p6-ta'))) self.setState({p6Menu:null,p6At:null}); },true); }
  const menu=(x)=>()=>{ const on=s.p6Menu!==x; put({p6Menu:on?x:null,p6At:null}); if(on) setTimeout(()=>{ const e=document.querySelector('.p6-pop [aria-checked=true]')||document.querySelector('.p6-pop button:not(:disabled)'); if(e) e.focus({preventScroll:true}); },30); };
  for(const x of ['add','mode','model']){ o['p6M_'+x]=s.p6Menu===x; o['p6X_'+x]=String(s.p6Menu===x); o['p6T_'+x]=menu(x); }
  o.p6MK=(e)=>{ if(e.key==='Escape'||e.key==='Tab'){ e.preventDefault(); put({p6Menu:null}); focus(); return; } const d=e.key==='ArrowDown'?1:e.key==='ArrowUp'?-1:0; if(!d) return; e.preventDefault(); const l=[...e.currentTarget.querySelectorAll('button:not(:disabled)')]; l[(l.indexOf(document.activeElement)+d+l.length)%l.length].focus(); };
  const PM={ask:'Ask first',accept:'Accept edits',plan:'Plan'};
  for(const x in PM){ o['p6v_'+x]=()=>{ put({p6Perm:x,p6Menu:null}); focus(); }; o['p6vc_'+x]=String(s.p6Perm===x); }
  for(const x of ['Opus','Sonnet','Haiku']){ o['p6w_'+x]=()=>{ put({p6Model:x,p6Menu:null}); focus(); }; o['p6wc_'+x]=String(s.p6Model===x); }
  o.p6ModeL=PM[s.p6Perm]; o.p6ModeA='Mode, '+PM[s.p6Perm]; o.p6HasM=ag==='Claude Code'; o.p6ModelL=s.p6Model; o.p6ModelA='Model, '+s.p6Model;
  const token=(g)=>()=>{ const t=text&&!/\s$/.test(text)?text+' @':text+'@'; put({note:t,draft:t,p6Menu:null,p6At:{at:t.length-1,q:'',i:0,g}}); focus(); };
  o.p6aFile=token('f'); o.p6aPage=token('p'); o.p6NoSel=!isSel; o.p6SelT=isSel?'TripRow':'Click a tag on the canvas to select an element first';
  o.p6aSel=()=>{ put({p6Menu:null,p6Men:men.includes('sel')?men:[...men,'sel']}); focus(); };
  o.p6aShot=()=>{ put({p6Menu:null,p6Miss:'Drag over part of a page to take a screenshot'}); focus(); };
  o.p6aImg=()=>{ const i=document.createElement('input'); i.type='file'; i.accept='image/*'; i.onchange=()=>{ if(i.files[0]) self.setState({p6Img:i.files[0].name}); focus(); }; i.click(); put({p6Menu:null}); };
  o.p6Follow=()=>{ self.p6F=null; put({p6Follow:!s.p6Follow}); }; o.p6FolP=String(s.p6Follow); o.p6FolT=s.p6Follow?'Stop following the agent':'Follow the agent on the canvas and in the code';
  const move=v.move,up=v.up;
  return {...o,
    p6Text:text,p6Type:type,p6Off:off,p6Send:send,p6CanS:!busy||!off,p6SendT:busy?'Add to queue (Enter)':'Send (Enter)',p6Say:s.p6Miss||'',
    p6Rows:Math.min(6,text.split('\n').reduce((n,l)=>n+Math.max(1,Math.ceil(l.length/38)),0)),
    p6Hint:busy?'Queue the next message':att?'What should change here?':`Message ${ag}, @ to add context, / for commands`,
    p6Key:key,
    p6Drop:()=>{ put({...NOSHOT,mode:'use',p6Res:open}); focus(); },
    p6Keep:()=>{ if(!att) v.keep(); put({p6Res:false,p9k:{}}); focus(); },
    p6Undo:()=>{ (v.p9rejall||v.undo)(); put({p6Res:false,...(att?{}:{...NOSHOT,mode:'use'})}); self.p6I=false; focus(); },
    p6Stop:()=>{ v.undo(); self.p6P=false; put({p6Res:null,p6Shot:false,...(text?{}:{note:s.asked,draft:s.asked}),...(s.p6Txt&&!att?{...NOSHOT,mode:'use'}:{})}); self.p6I=false; focus(); },
    move:(e)=>{ const was=s.sent,first=!s.drag; move(e); if(self.state.drag&&first) self.setState({p6Crop:null,p6Miss:false,p6Res:open,p6Shot:was,p6Old:att?{crop:c,shot:s.p6Shot}:null,p6Was:was,p6Mode:s.mode}); if(self.state.drag&&(first?was:s.p6Was)) self.setState({sent:true}); },
    up:(e)=>{ const dragging=s.drag,k=dragging&&s.rect?crop(s.rect):null,ok=k&&k.pw>14&&k.ph>14; up(e); if(!dragging) return;
      if(ok) self.setState({p6Crop:k,mode:'ask'}); else { const old=s.p6Old; self.setState({rect:old?s.rect:null,p6Crop:old?old.crop:null,p6Shot:Boolean(old&&old.shot),p6Miss:k?'Drag over a larger area':'Drag over part of a page',mode:old?'ask':s.p6Mode==='edit'?'edit':'use'}); } focus(); } };
} })
