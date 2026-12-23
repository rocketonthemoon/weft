class Component extends DCLogic {
state = INIT;
componentDidMount(){ this.rs=()=>this.setState({vw:window.innerWidth,vh:window.innerHeight}); window.addEventListener('resize',this.rs); this.rs(); }
componentWillUnmount(){ clearTimeout(this.t); window.removeEventListener('resize',this.rs); }
fit(b,z=1){ const s=Math.min((b.r-b.l)/640,(b.b-b.t)/440)*z; return {x:(b.l+b.r)/2,y:(b.t+b.b)/2,s}; }
cam(b,P,at){ if(at!=='all'){ const f=this.fit(b),p=P[at]; return {z:f.s,tx:f.x-p[0]*f.s,ty:f.y-p[1]*f.s}; }
  const v=Object.values(P),x0=Math.min(...v.map(p=>p[0]))-320,x1=Math.max(...v.map(p=>p[0]))+320,y0=Math.min(...v.map(p=>p[1]))-290,y1=Math.max(...v.map(p=>p[1]))+220;
  const z=Math.min((b.r-b.l)/(x1-x0),(b.b-b.t)/(y1-y0)); return {z,tx:(b.l+b.r)/2-(x0+x1)/2*z,ty:(b.t+b.b)/2-(y0+y1)/2*z}; }
box(W,H,s){ return {l:304,r:W-344,t:116,b:H-72}; }
arr(k,at,b,W,H){ const I={home:0,trips:1,detail:2,pay:3},i=I[k],all=at==='all',c=all?1:I[at],me=k===at; const X=[-345,345,-345,345],Y=[0,0,535,535],P={home:[0,0],trips:[700,0],detail:[0,560],pay:[700,560]},c1=this.cam(b,P,at); return {x:P[k][0]*c1.z+c1.tx,y:P[k][1]*c1.z+c1.ty,s:c1.z}; }
vars(W,H,b,at){ return {}; }
base(){
  const s=this.state,F=Math.min(s.vw/1440,s.vh/900)||1,W=s.vw/F,H0=s.vh/F,live=s.step>1,H=H0-22-(live&&s.sheet?196:0),b=this.box(W,H,s),ks=['home','trips','detail','pay'],o={},set=(x)=>()=>this.setState('rect' in x?{auto:false,...x}:x);
  const y=(v)=>v?'y':'n',go=(at)=>()=>{ if(Date.now()-(this.dt||0)<120) return; this.setState({auto:false,at,rect:null,mode:'use'}); },m=(x)=>s.mode===x; let foc=s.at==='all'?'trips':s.at;
  for(const k of ks){ const p=this.arr(k,s.at,b,W,H),up=s.step>2; o['p_'+k]={transformOrigin:'50% 50%',transform:`translate3d(${p.x-320}px,${p.y-220+(up?0:90)}px,${p.d||0}px) rotateY(${p.ry||0}deg) rotate(${p.a||0}deg) scale(${p.s})`,opacity:up?(p.o??1):0,zIndex:p.z||1,transition:'transform .75s cubic-bezier(.3,0,.1,1),opacity .4s',pointerEvents:up&&(p.o??1)>.05?'auto':'none',visibility:up&&(p.o??1)>.05?'visible':'hidden'}; o['see_'+k]=go(k); o['l_'+k]={fontSize:13/p.s}; o['on_'+k]=y(s.at===k); }
  const af=this.arr('trips','trips',b,W,H),r=s.rect||(s.auto?{x:af.x-296*af.s,y:af.y-52*af.s,w:592*af.s,h:84*af.s}:null); let best=foc,d=1e9; if(r) for(const k of ks){ const p=this.arr(k,s.at,b,W,H); if((p.o??1)<.1) continue; const q=Math.hypot(r.x+r.w/2-p.x,r.y+r.h/2-p.y)-(k===s.at?200:0); if(q<d){d=q;best=k;} }
  const q=this.arr(best,s.at,b,W,H),k=r?Math.min(262/r.w,120/r.h):1,cardOn=live&&m('ask')&&Boolean(r)&&!s.drag;
  ks.forEach(x=>o['th_'+x]=Boolean(r)&&best===x);
  const pt=(e)=>{ const g=e.currentTarget,a=g.getBoundingClientRect(),f=a.width/g.offsetWidth||1; return {x:(e.clientX-a.left)/f,y:(e.clientY-a.top)/f}; };
  const row=(on)=>({appearance:'none',margin:0,font:'inherit',cursor:'pointer',display:'flex',alignItems:'center',width:'100%',boxSizing:'border-box',padding:'0 20px',border:'1px solid #d5dfe2',background:'#fff',height:on?s.h:68,gap:on?s.g:14,borderRadius:on?s.r:12});
  const n=(s.sent||s.h!==68||s.r!==12||s.g!==14)?1:0,ch=290; let cy=r?r.y+r.h+16:0; if(cy+ch>H-10) cy=r?Math.max(10,r.y-ch-16):0;
  const pick=(p)=>()=>{ clearTimeout(this.t); this.setState({proj:p,step:0}); };
  return {...o,...this.vars(W,H,b,s.at),
    root:{width:W,height:H0,position:'absolute',left:0,top:0,transformOrigin:'0 0',transform:`scale(${F})`,overflow:'hidden'},mainS:{bottom:0},dkS:{position:'absolute',bottom:`${live&&s.sheet?234:38}px`},
    homeOn:!live,live,asking:s.step===1&&s.proj===0,idle:s.step===0||s.proj!==0,hint:!live&&s.proj!==0,ready:s.step>2,pick0:pick(0),pick1:pick(1),pick2:pick(2),k0:y(s.proj===0),k1:y(s.proj===1),k2:y(s.proj===2),
    draft:s.draft,type:(e)=>this.setState({draft:e.target.value}),submit:(e)=>{e.preventDefault();if(!live&&s.draft.trim()&&s.proj===0)this.setState({step:1});},
    send:()=>{ if(!s.draft.trim()) return; if(!live){ if(s.proj===0) this.setState({step:1}); } else this.setState({mode:'ask',at:'trips',rect:s.rect||(()=>{const f=this.arr("trips","trips",b,W,H);return {x:f.x-296*f.s,y:f.y-48*f.s,w:592*f.s,h:76*f.s}})(),asked:s.draft,sent:true,committed:false,draft:''}); },
    reset:set({step:0}),back:()=>{ clearTimeout(this.t); this.setState({step:0,at:'all',mode:'use',rect:null,sheet:false,draft:'Run it and show me every page'}); },run:()=>{ clearTimeout(this.t); this.setState({step:2,sheet:true,tab:'term',draft:'',at:'all',mode:'use'}); this.t=setTimeout(()=>this.setState({step:3}),2600); },
    goHome:go('home'),goTrips:go('trips'),goDetail:go('detail'),goPay:go('pay'),fit:set({at:'all',rect:null,mode:m('edit')?'use':s.mode}),uOn:y(m('use')),eOn:y(m('edit')),aOn:y(m('ask')),nask:y(!m('use')),
    toUse:set({mode:'use',rect:null}),toEdit:set({mode:'edit',at:'trips',rect:null}),toAsk:set({mode:'ask',rect:null,at:s.at==='all'?'trips':s.at}),isEdit:live&&m('edit'),tChat:y(!m('edit')),toChat:set({mode:'use',rect:null}),resized:s.h!==68||s.r!==12||s.g!==14,msg:s.sent?'Show platforms on the trip list':'Adjust the trip rows',undoAll:set({sent:false,h:68,r:12,g:14,committed:false}),isAsk:live&&m('ask'),notEdit:!m('edit'),
    down:(e)=>{ if(e.button) return; this.p0=pt(e); },
    move:(e)=>{ const a=this.p0; if(!a||!e.buttons) { if(a&&!e.buttons) this.p0=null; return; } const p=pt(e); if(!s.drag&&Math.hypot(p.x-a.x,p.y-a.y)<8) return; if(!s.drag) try{e.currentTarget.setPointerCapture(e.pointerId)}catch(_){}
      this.setState({auto:false,mode:'ask',sent:false,note:s.drag?s.note:'',drag:a,rect:{x:Math.min(a.x,p.x),y:Math.min(a.y,p.y),w:Math.abs(a.x-p.x),h:Math.abs(a.y-p.y)}}); },
    up:()=>{ this.p0=null; if(!s.drag) return; this.dt=Date.now(); const ok=r&&r.w>14&&r.h>14; this.setState({drag:null,rect:ok?r:null,mode:ok?'ask':'use'}); },
    zoomed:s.at!=='all',tgS:{fontSize:12/af.s,padding:`${3/af.s}px ${9/af.s}px`,borderRadius:6/af.s},sel0:set({mode:'edit',at:'trips',rect:null,sel:0}),sel1:set({mode:'edit',at:'trips',rect:null,sel:1}),sel2:set({mode:'edit',at:'trips',rect:null,sel:2}),
    hasRect:Boolean(r),rcS:r?{left:r.x,top:r.y,width:r.w,height:r.h}:{},cardOn,cardPos:r?{left:Math.max(16,Math.min(W-340,r.x)),top:cy}:{},where:{home:'/',trips:'/trips',detail:'/trips/[id]',pay:'/checkout'}[best],
    thBox:r?{width:r.w*k,height:r.h*k}:{display:'none'},thIn:{position:'absolute',left:0,top:0,width:640,height:440,transformOrigin:'0 0',transform:r?`scale(${k*q.s}) translate(${-(r.x-(q.x-320*q.s))/q.s}px,${-(r.y-(q.y-220*q.s))/q.s}px)`:'none',fontFamily:'Geist,sans-serif',lineHeight:1.4},
    note:s.note,typeNote:(e)=>this.setState({note:e.target.value}),sendNote:()=>{ if(s.note.trim()) this.setState({sent:true,asked:s.note,committed:false}); },asked:s.asked,sent:s.sent,notSent:!s.sent,nochat:!cardOn,keep:set({mode:'use',rect:null}),undo:set({sent:false}),
    row0:row(s.all||!s.sel),row1:row(s.all||s.sel===1),row2:row(s.all||s.sel===2),ringS:{left:24,top:168+(s.sel||0)*((s.all?s.h:68)+12),width:592,height:s.h+16,borderRadius:s.r+6},h:s.h,r:s.r,g:s.g,set_h:(e)=>this.setState({h:+e.target.value,committed:false}),set_r:(e)=>this.setState({r:+e.target.value,committed:false}),set_g:(e)=>this.setState({g:+e.target.value,committed:false}),
    toAll:set({all:true}),toOne:set({all:false}),bAll:y(s.all),bOne:y(!s.all),cls:`h-[${s.h}px] rounded-[${s.r}px] gap-[${s.g}px]`,
    sheet:live&&s.sheet,toggleSheet:set({sheet:!s.sheet}),isT:s.tab==='term',isC:s.tab==='code',isG:s.tab==='git',tabTerm:set({sheet:true,tab:'term'}),tabCode:set({sheet:true,tab:'code'}),tabGit:set({sheet:true,tab:'git'}),bT:y(s.tab==='term'),bC:y(s.tab==='code'),bG:y(s.tab==='git'),
    clean:!n,done:Boolean(n&&s.committed),dirty:Boolean(n&&!s.committed),commit:set({committed:true}),changeText:n?(s.committed?'Committed':'1 change'):'No changes',nextStep:n?(s.committed?'Create PR':'Commit 1 change'):'No changes' };
}

renderVals(){ const s=this.state, v=this.base(), set=(x)=>()=>this.setState(x); for(const f of PARTS) Object.assign(v,f(s,v,set,this)); return v; }
}