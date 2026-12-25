({
  state:{p4tip:true},
  vars:(s,v,set,self)=>{
    // Read the real camera from the artboard, so tags and outlines stay the same size on screen at any zoom.
    const t=String((v.p_trips||{}).transform||''),m=t.match(/translate3d\((-?[\d.e-]+)px, ?(-?[\d.e-]+)px/),q=t.match(/ scale\(([\d.]+)/);
    const z=q?+q[1]:1,ox=(m?+m[1]:0)+320*(1-z),oy=(m?+m[2]:0)+220*(1-z),sel=s.sel||0,edit=v.isEdit;
    const high=(i)=>s.all||sel===i?s.h:68,top=(i)=>{let y=176;for(let j=0;j<i;j++)y+=high(j)+12;return y;};
    const tip=Boolean(s.p4tip&&s.at==='trips'&&!s.sent&&!edit&&!s.rect&&!s.auto&&!s.drag),px={'--p4-u':1/z+'px'};
    // Whole screen pixels keep the tag edges sharp.
    px['--p4-x']=(Math.round(ox+52*z)-ox)/z-32+'px';
    for(const i of [0,1,2]){ px['--p4-y'+i]=(Math.round(oy+top(i)*z)-10-oy)/z-top(i)+'px'; px['--p4-o'+i]=edit?(sel===i?1:0):(tip&&i===0?1:0); px['--p4-l'+i]=edit&&s.all&&sel!==i?'color-mix(in srgb,var(--blue) 55%,transparent)':'transparent'; }
    for(const i of [0,1,2]) px['--p4-pe'+i]=px['--p4-o'+i]?'auto':'none';
    if(edit&&!sel) px['--p4-o0k']=1;
    // While a drag or its screenshot is on the page, tags and hover outlines stay out of the way.
    if(s.drag||s.rect||s.auto) Object.assign(px,{'--p4-hov':0,'--p4-hpe':'none','--p4-h':'transparent'});
    if(!self.p4esc){ self.p4esc=(e)=>{ if(e.key==='Escape'&&!e.defaultPrevented&&self.state.mode==='edit') self.setState({mode:'use',rect:null}); }; window.addEventListener('keydown',self.p4esc); }
    return {
      p4tip:tip,
      p4hide:()=>{ self.setState({p4tip:false}); const b=document.querySelector('.p4-all'); if(b) b.focus(); },
      p_trips:{...v.p_trips,...px},
      tgS:{},
      ringS:{left:32,top:top(sel),width:576,height:high(sel),borderRadius:s.r}
    };
  }
})
