({ state:{ pane:'pages', p11q:'TripRow', p11open:{web:true,comp:true}, p11note:'', p11asked:true, p11res:false, p11b:false },
vars:(s,v,set,self)=>{
  const o={}, N=['pages','files','search','images','run','git','comments','settings'];
  for(const n of N){ o['pane_'+n]=set({pane:n}); o['paneOn_'+n]=s.pane===n?'y':'n'; o['paneIs_'+n]=s.pane===n; }
  const f=s.p11open||{}, tog=(k)=>()=>self.setState({p11open:{...f,[k]:!f[k]}});
  o.p11tWeb=tog('web'); o.p11tComp=tog('comp'); o.p11tApi=tog('api'); o.p11tCmd=tog('cmd');
  o.p11oWeb=f.web?'y':'n'; o.p11oComp=f.comp?'y':'n'; o.p11oApi=f.api?'y':'n'; o.p11oCmd=f.cmd?'y':'n';
  o.p11Web=!!f.web; o.p11Comp=!!(f.web&&f.comp); o.p11Api=!!f.api; o.p11Cmd=!!(f.api&&f.cmd);
  const changed=((v.p7landed===undefined?s.sent:v.p7landed)||v.resized)&&!s.committed; o.p11mWeb=changed; o.p11mApi=Boolean((v.p7landed===undefined?s.sent:v.p7landed)&&!s.committed); o.p11noCh=!changed;
  const q=(s.p11q||'').trim().toLowerCase(), hit=(t)=>q.length>1&&t.toLowerCase().includes(q);
  o.p11q=s.p11q; o.p11qIn=(e)=>self.setState({p11q:e.target.value}); o.p11qx=set({p11q:''}); o.p11hasQ=q.length>0;
  const A=['TripRow components/TripRow.tsx export function TripRow','TripRow app/trips/page.tsx <TripRow key trip />','Trip api/trips.go type Trip struct','Checkout app/checkout/page.tsx Pay and get tickets','/trips Split to Hvar 3 departures TripRow'];
  o.p11h0=hit(A[0]);o.p11h1=hit(A[1]);o.p11h2=hit(A[2]);o.p11h3=hit(A[3]);o.p11h4=hit(A[4]); o.p11code=o.p11h0||o.p11h1||o.p11h2||o.p11h3; o.p11none=q.length>1&&!o.p11code&&!o.p11h4; o.p11idle=q.length<2;
  o.p11edit=set({mode:'edit',at:'trips',rect:null,sel:0}); o.p11api=s.sent?'Restarted, ready on :8080':'Ready on :8080';
  o.p11res=s.p11res; o.p11open1=!s.p11res; o.p11resolve=set({p11res:true}); o.p11reopen=set({p11res:false}); o.p11askC=set({mode:'use',draft:'Make the price easier to spot',p11asked:false}); o.p11count=s.p11res?'0':'1';
  o.p11a1=s.p11b?'n':'y'; o.p11a2=s.p11b?'y':'n'; o.p11auto=set({p11b:true}); o.p11ask1=set({p11b:false});
  o.p11tsx=set({sheet:true,tab:'code',p8file:'tsx',p8cp:''}); o.p11go=set({sheet:true,tab:'code',p8file:'go',p8cp:''});
  o.p11c0=(s.p2cmd||[])[0]||'go run ./cmd/api'; o.p11c1=(s.p2cmd||[])[1]||'pnpm dev';
  o.p11tA=set({sheet:true,tab:'term',p8proc:'api'}); o.p11tB=set({sheet:true,tab:'term',p8proc:'web'});
  o.p11ag=(e)=>{ if(v.p7agents) v.p7agents(e); };
  o.p11cur=(s.sheet&&s.tab==='code'&&s.p8file!=='go')?'y':'n'; o.p11anyOpen=!!(f.web||f.api); o.p11fold=set({p11open:{}});
  return o; } })
