({
state:{p5w:576,p5f:'#FFFFFF',p5o:'#D5DFE2',p5b:1,p5alt:{},p5st:'saved',p5d:null,p5open:{a:true,l:true,f:true,o:true}},
vars:(s,v,set,self)=>{
  const D={h:68,r:12,g:14,p5w:576,p5f:'#FFFFFF',p5o:'#D5DFE2',p5b:1},K=Object.keys(D),y=(b)=>b?'y':'n',sel=s.sel||0,o={};
  const cur=Object.fromEntries(K.map(k=>[k,s[k]])),of=(i)=>s.all||i===sel?cur:(s.p5alt[i]||D),rows=[0,1,2].map(of);
  const diff=(c)=>K.some(k=>c[k]!==D[k]),changed=rows.some(diff),n=Boolean(s.sent||changed),files=s.sent?'2 files':'1 file';
  /* every edit: on the page now, written to the file once the person pauses */
  const save=(x)=>{ clearTimeout(self.p5t); self.setState({committed:false,...x,p5st:'page'});
    self.p5t=setTimeout(()=>{ self.setState({p5st:'saving'}); self.p5t=setTimeout(()=>self.setState({p5st:'saved'}),1600); },1600); };
  const F={w:['p5w',480,576,'Width'],h:['h',48,72,'Height'],r:['r',0,34,'Corners'],g:['g',4,40,'Gap'],b:['p5b',0,6,'Thickness']},d=s.p5d;
  const put=(k,x,p5d)=>{ const key=F[k][0]; if(s[key]===x) return self.setState({p5d}); if(v['set_'+k]) v['set_'+k]({target:{value:x}}); save({[key]:x,p5d}); };
  const clamp=(k,x)=>Math.max(F[k][1],Math.min(F[k][2],Math.round(x)));
  let hint='',hintAt='';
  for(const k in F){ const [key,lo,hi,name]=F[k],mine=d&&d.k===k,bad=Boolean(mine&&(d.v===''||+d.v<lo||+d.v>hi));
    if(bad&&d.v!==''){ hint=`${name} can be ${lo} to ${hi} px`; hintAt=k; }
    o['p5v_'+k]=mine?d.v:String(s[key]); o['p5x_'+k]=bad&&d.v!==''?'true':'false';
    o['p5c_'+k]=(e)=>{ const t=e.target.value.replace(/\D/g,'').slice(0,3),x=+t,p={k,v:t}; if(t!==''&&x>=lo&&x<=hi) put(k,x,p); else self.setState({p5d:p}); };
    o['p5s_'+k]=(e)=>put(k,clamp(k,+e.target.value),null);
    o['p5q_'+k]=()=>{ if(mine) d.v===''?self.setState({p5d:null}):put(k,clamp(k,+d.v),null); };
    o['p5k_'+k]=(e)=>{ const t=e.currentTarget,up=e.key==='ArrowUp',dn=e.key==='ArrowDown';
      if(up||dn){ e.preventDefault(); const from=mine&&d.v!==''?+d.v:s[key]; put(k,clamp(k,from+(up?1:-1)*(e.shiftKey?10:1)),null); setTimeout(()=>t.select(),0); }
      else if(e.key==='Enter'){ e.preventDefault(); o['p5q_'+k](); setTimeout(()=>t.select(),0); }
      else if(e.key==='Escape'){ e.preventDefault(); if(!mine) return t.blur(); self.setState({p5d:null}); setTimeout(()=>t.select(),0); } };
    o['p5r_'+k]={'--p5':(s[key]-lo)/(hi-lo)}; }
  const C={f:['p5f',{surface:'#FFFFFF',soft:'#DFF0EE',mist:'#DFE7E9'}],o:['p5o',{border:'#D5DFE2',field:'#B9C7CB',brand:'#0B655E',text:'#12262B'}]};
  for(const c in C){ const [key,names]=C[c],mine=d&&d.k===c,val=s[key],hex=(t)=>{ const m=t.replace(/[^0-9a-f]/gi,'').toUpperCase(); return m.length===6?'#'+m:m.length===3?'#'+[...m].map(q=>q+q).join(''):null; };
    const go=(x,p5d)=>x===val?self.setState({p5d}):save({[key]:x,p5d});
    o['p5v_'+c]=mine?d.v:val.slice(1); o['p5p_'+c]=val.toLowerCase(); 
    o['p5c_'+c]=(e)=>{ const t=e.target.value.replace(/[^0-9a-f]/gi,'').slice(0,6).toUpperCase(); t.length===6?go('#'+t,{k:c,v:t}):self.setState({p5d:{k:c,v:t}}); };
    o['p5i_'+c]=(e)=>go(e.target.value.toUpperCase(),null);
    o['p5q_'+c]=()=>{ if(mine) go(hex(d.v)||val,null); };
    o['p5k_'+c]=(e)=>{ const t=e.currentTarget; if(e.key==='Enter'){ e.preventDefault(); o['p5q_'+c](); setTimeout(()=>t.select(),0); } else if(e.key==='Escape'){ e.preventDefault(); if(!mine) return t.blur(); self.setState({p5d:null}); setTimeout(()=>t.select(),0); } };
    for(const q in names){ o[`p5_${c}_${q}`]=()=>go(names[q],null); o[`p5a_${c}_${q}`]=val===names[q]?'true':'false'; } }
  const op=s.p5open; for(const k in op){ o['p5sec_'+k]=op[k]; o['p5shut_'+k]=!op[k]; o['p5exp_'+k]=String(op[k]); o['p5tog_'+k]=()=>self.setState({p5d:null,p5open:{...op,[k]:!op[k]}}); }
  for(const k in F) o['p5bad_'+k]=hintAt===k;
  const alt=()=>({...s.p5alt,[sel]:cur});
  const pick=(i)=>()=>self.setState({...(s.all||i===sel?{}:{p5alt:alt(),...(s.p5alt[i]||D)}),p5d:null,auto:false,mode:'edit',at:'trips',rect:null,sel:i});
  const scope=(all)=>()=>{ if(all===s.all) return; changed||diff(cur)?save({all,p5d:null}):self.setState({all}); };
  const zero={...D,p5alt:{},p5d:null},st=changed||s.p5st!=='saved'?s.p5st:'clean';
  const css=(c)=>({width:c.p5w,height:c.h,gap:c.g,borderRadius:c.r,background:c.p5f,border:`${c.p5b}px solid ${c.p5o}`});
  const cc=diff(cur)?cur:(rows.find(diff)||cur),top=176+rows.slice(0,sel).reduce((a,c)=>a+c.h+12,0);
  return {...o,row0:{...v.row0,...css(rows[0])},row1:{...v.row1,...css(rows[1])},row2:{...v.row2,...css(rows[2])},
    ringS:{...v.ringS,top,width:s.p5w,height:s.h},sel0:pick(0),sel1:pick(1),sel2:pick(2),toAll:scope(true),toOne:scope(false),
    resized:changed,clean:!n,done:n&&s.committed,dirty:n&&!s.committed,changeText:n?(s.committed?'Committed':files+' changed'):'No changes',nextStep:n?(s.committed?'Create PR':'Commit '+files):'No changes',
    undoAll:()=>{ clearTimeout(self.p5t); self.setState({...zero,sent:false,committed:false,p5st:'saved'}); },
    cls:`h-[${cc.h}px] rounded-[${cc.r}px] gap-[${cc.g}px]`+(cc.p5w!==D.p5w?` w-[${cc.p5w}px]`:'')+(cc.p5f!==D.p5f?` bg-[${cc.p5f}]`:'')+(cc.p5b!==D.p5b?` border-[${cc.p5b}px]`:'')+(cc.p5o!==D.p5o?` border-[${cc.p5o}]`:''),
    p5reset:()=>save(zero),p5changed:changed,p5row:sel+1,p5all:s.all,p5one:!s.all,p5width:s.p5w,p5thick:s.p5b,p5msg:hint,
    p5sel:(e)=>e.target.select(),
    p5page:s.p5st!=='saved'&&changed,p5isClean:st==='clean',p5isPage:st==='page',p5isSaving:st==='saving',p5isSaved:st==='saved'};
}
})
