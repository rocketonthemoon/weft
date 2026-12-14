package export

import (
	"strings"
)

// ShaderRuntimeScript returns the self-contained standalone WebGL runtime used in
// /render/:id, /preview/:id/frame, and opt-in standalone HTML exports so shader layers
// match the editor canvas deterministically without external dependencies.
const ShaderRuntimeScript = `(function(){
  if (typeof document === "undefined" || typeof window === "undefined") return;
  var targets = [].slice.call(document.querySelectorAll("[data-weft-shader]"));
  if (!targets.length) { window.__weftShadersReady = Promise.resolve(true); return; }

  var VERT = "attribute vec2 a_pos;varying vec2 v_uv;void main(){v_uv=a_pos*0.5+0.5;gl_Position=vec4(a_pos,0.0,1.0);}";
  var PREAMBLE = [
    "precision mediump float;",
    "varying vec2 v_uv;",
    "uniform sampler2D u_tex;uniform float u_hasTex;uniform vec2 u_res;uniform float u_time;",
    "uniform float u_intensity;uniform float u_scale;uniform float u_grain;uniform float u_refraction;",
    "uniform float u_seed;uniform vec3 u_colorA;uniform vec3 u_colorB;",
    "float hash21(vec2 p){p=fract(p*vec2(123.34,456.21)+u_seed*0.173);p+=dot(p,p+45.32);return fract(p.x*p.y);}",
    "float noise2(vec2 p){vec2 i=floor(p),f=fract(p),u=f*f*(3.0-2.0*f);return mix(mix(hash21(i),hash21(i+vec2(1.0,0.0)),u.x),mix(hash21(i+vec2(0.0,1.0)),hash21(i+vec2(1.0,1.0)),u.x),u.y);}",
    "float fbm(vec2 p){float v=0.0,a=0.5;for(int i=0;i<4;i++){v+=a*noise2(p);p=p*2.03+vec2(17.1,31.7);a*=0.5;}return v;}",
    "vec4 sampleSrc(vec2 uv){vec2 c=clamp(uv,0.001,0.999);if(u_hasTex>0.5)return texture2D(u_tex,c);float g=smoothstep(0.0,1.0,0.35+0.45*c.x+0.25*(1.0-c.y));return vec4(mix(u_colorA,u_colorB,g),1.0);}",
    "float luma(vec3 c){return dot(c,vec3(0.299,0.587,0.114));}"
  ].join("\n");

  var FRAGS = {
    "paper-texture": PREAMBLE + "\nvoid main(){vec2 p=v_uv*(u_res/180.0)*max(0.3,u_scale);float fiber=fbm(p*3.5);float weave=fbm(vec2(p.x*16.0,p.y*2.4))*0.5+fbm(vec2(p.x*2.4,p.y*16.0))*0.5;float fine=hash21(v_uv*u_res+fract(u_seed)*19.0);float h=fiber*0.55+weave*0.3+fine*(0.15+u_grain*0.35);vec2 grad=vec2(noise2(p*6.0+vec2(0.02,0.0))-noise2(p*6.0-vec2(0.02,0.0)),noise2(p*6.0+vec2(0.0,0.02))-noise2(p*6.0-vec2(0.0,0.02)));vec4 base=sampleSrc(v_uv+grad*0.02*u_refraction);vec3 pt=mix(u_colorB,u_colorA,clamp(h,0.0,1.0));vec3 lit=base.rgb*mix(vec3(1.0),pt*1.12,0.55*u_intensity)+(h-0.5)*0.24*u_intensity;gl_FragColor=vec4(clamp(lit,0.0,1.0),u_hasTex>0.5?base.a:1.0);}",
    "fluted-glass": PREAMBLE + "\nvoid main(){float ribs=max(4.0,22.0*u_scale);float phase=v_uv.x*ribs+u_time*0.35;float cell=fract(phase)-0.5;float flute=sin(phase*6.28318);float disp=(cell*0.7+flute*0.3)*0.055*u_refraction*u_intensity;float ch=0.008*u_refraction*u_intensity;float r=sampleSrc(vec2(v_uv.x+disp+ch,v_uv.y)).r;float g=sampleSrc(vec2(v_uv.x+disp,v_uv.y)).g;float b=sampleSrc(vec2(v_uv.x+disp-ch,v_uv.y)).b;vec4 center=sampleSrc(vec2(v_uv.x+disp,v_uv.y));float ridge=pow(max(0.0,1.0-abs(cell)*2.0),4.0)*0.22*u_intensity;float spec=pow(max(0.0,flute),6.0)*0.14*u_intensity;float n=(hash21(v_uv*u_res)-0.5)*0.08*u_grain;vec3 col=mix(center.rgb,vec3(r,g,b),0.85)+u_colorA*(ridge+spec)+n;gl_FragColor=vec4(clamp(col,0.0,1.0),u_hasTex>0.5?center.a:1.0);}",
    "water": PREAMBLE + "\nvoid main(){vec2 p=v_uv*(4.5*max(0.3,u_scale));float t=u_time*0.9;float w1=fbm(p+vec2(t*0.35,-t*0.25));float w2=fbm(p*1.7-vec2(t*0.28,t*0.42)+w1*1.1);vec2 offs=vec2(w1-0.5,w2-0.5)*0.075*u_refraction*u_intensity;vec4 src=sampleSrc(v_uv+offs);float caustic=pow(clamp(1.0-abs(sin((w1+w2)*7.5)),0.0,1.0),5.0);vec3 tint=mix(src.rgb,mix(u_colorB,u_colorA,clamp(w2*1.2,0.0,1.0)),u_hasTex>0.5?0.22*u_intensity:0.9)+u_colorA*(caustic*0.38*u_intensity);gl_FragColor=vec4(clamp(tint,0.0,1.0),u_hasTex>0.5?src.a:1.0);}",
    "image-dithering": PREAMBLE + "\nfloat bayer4(vec2 px){float idx=floor(mod(px.y,4.0))*4.0+floor(mod(px.x,4.0));if(idx<0.5)return 0.0;if(idx<1.5)return 0.5;if(idx<2.5)return 0.125;if(idx<3.5)return 0.625;if(idx<4.5)return 0.75;if(idx<5.5)return 0.25;if(idx<6.5)return 0.875;if(idx<7.5)return 0.375;if(idx<8.5)return 0.1875;if(idx<9.5)return 0.6875;if(idx<10.5)return 0.0625;if(idx<11.5)return 0.5625;if(idx<12.5)return 0.9375;if(idx<13.5)return 0.4375;if(idx<14.5)return 0.8125;return 0.3125;}\nvoid main(){float cell=max(1.0,floor(2.0*u_scale));vec2 gu=(floor(v_uv*u_res/cell)*cell+0.5*cell)/u_res;vec4 src=sampleSrc(gu);float y=luma(src.rgb)+(hash21(gu*120.0)-0.5)*0.18*u_grain;float th=bayer4(floor(v_uv*u_res/cell));vec3 col=mix(src.rgb,mix(u_colorB,u_colorA,step(th,y)),u_intensity);gl_FragColor=vec4(col,u_hasTex>0.5?src.a:1.0);}",
    "halftone-dots": PREAMBLE + "\nvoid main(){vec4 src=sampleSrc(v_uv);float ang=0.52+u_refraction*0.6;mat2 rot=mat2(cos(ang),-sin(ang),sin(ang),cos(ang));float pitch=max(4.0,12.0/max(0.35,u_scale));vec2 st=(rot*(v_uv*u_res))/pitch;float d=length(fract(st)-0.5);float rad=sqrt(clamp(1.0-luma(src.rgb),0.0,1.0))*0.62;float ink=1.0-smoothstep(rad-0.07,rad+0.07,d);gl_FragColor=vec4(mix(src.rgb,mix(u_colorA,u_colorB,ink),u_intensity),u_hasTex>0.5?src.a:1.0);}",
    "halftone-cmyk": PREAMBLE + "\nfloat dotScreen(vec2 px,float ang,float val,float pitch){mat2 r=mat2(cos(ang),-sin(ang),sin(ang),cos(ang));vec2 g=fract((r*px)/pitch)-0.5;float rad=sqrt(clamp(val,0.0,1.0))*0.56;return 1.0-smoothstep(rad-0.07,rad+0.07,length(g));}\nvoid main(){vec4 src=sampleSrc(v_uv);float pitch=max(4.0,10.5/max(0.35,u_scale));vec2 px=v_uv*u_res;float k=1.0-max(max(src.r,src.g),src.b);float dm=max(0.001,1.0-k);float c=(1.0-src.r-k)/dm;float m=(1.0-src.g-k)/dm;float y=(1.0-src.b-k)/dm;vec3 cmyk=(vec3(1.0)-vec3(dotScreen(px,0.2618,c,pitch),dotScreen(px,1.309,m,pitch),dotScreen(px,0.0,y,pitch)))*(1.0-dotScreen(px,0.7854,k*0.85,pitch)*0.85);gl_FragColor=vec4(mix(src.rgb,clamp(mix(cmyk,u_colorA,0.08*(1.0-dotScreen(px,0.7854,k*0.85,pitch))),0.0,1.0),u_intensity),u_hasTex>0.5?src.a:1.0);}",
    "lens-distortion": PREAMBLE + "\nvoid main(){vec2 d=v_uv-0.5;float r2=dot(d,d);float k=(u_refraction-0.25)*1.45*max(0.2,u_scale)*u_intensity;vec2 uvG=0.5+d*(1.0+k*r2);vec4 cr=sampleSrc(0.5+d*(1.0+(k+0.06*u_intensity)*r2));vec4 cg=sampleSrc(uvG);vec4 cb=sampleSrc(0.5+d*(1.0+(k-0.06*u_intensity)*r2));float vig=smoothstep(0.85,0.22,length(d));vec3 col=vec3(cr.r,cg.g,cb.b)*mix(0.75,1.04,vig);float om=step(0.0,uvG.x)*step(uvG.x,1.0)*step(0.0,uvG.y)*step(uvG.y,1.0);gl_FragColor=vec4(mix(u_colorB*0.4,col,om),u_hasTex>0.5?cg.a:1.0);}",
    "heatmap": PREAMBLE + "\nvec3 thermal(float t){vec3 c0=vec3(0.05,0.05,0.18),c1=u_colorB,c2=vec3(0.76,0.14,0.58),c3=u_colorA,c4=vec3(1.0,0.96,0.72);if(t<0.25)return mix(c0,c1,t/0.25);if(t<0.55)return mix(c1,c2,(t-0.25)/0.3);if(t<0.82)return mix(c2,c3,(t-0.55)/0.27);return mix(c3,c4,(t-0.82)/0.18);}\nvoid main(){vec4 src=sampleSrc(v_uv);vec2 p=v_uv*(3.2*max(0.3,u_scale));float t=u_time*0.7;float plume=fbm(p+vec2(sin(t*0.4),cos(t*0.3))*0.7);float heat=clamp(mix(plume,(u_hasTex>0.5?luma(src.rgb):0.45)*0.75+plume*0.45,u_hasTex>0.5?0.68:0.25)+(hash21(v_uv*u_res)-0.5)*0.1*u_grain,0.0,1.0);gl_FragColor=vec4(mix(src.rgb,thermal(heat),u_intensity),u_hasTex>0.5?src.a:1.0);}",
    "liquid-metal": PREAMBLE + "\nvoid main(){vec2 p=v_uv*(3.6*max(0.3,u_scale));float t=u_time*0.65;float n1=fbm(p+vec2(t*0.3,-t*0.2));float n2=fbm(p*1.4+vec2(n1*2.2-t*0.25,n1*1.8+t*0.2));float e=0.02;float nx=fbm((p+vec2(e,0.0))*1.4+vec2(n1*2.2-t*0.25,n1*1.8+t*0.2))-n2;float ny=fbm((p+vec2(0.0,e))*1.4+vec2(n1*2.2-t*0.25,n1*1.8+t*0.2))-n2;vec3 norm=normalize(vec3(-nx*14.0*(0.4+u_refraction),-ny*14.0*(0.4+u_refraction),1.0));vec3 l=normalize(vec3(0.45,0.65,0.62));float diff=max(0.0,dot(norm,l));float spec=pow(max(0.0,dot(reflect(-l,norm),vec3(0.0,0.0,1.0))),18.0);float band=0.5+0.5*sin((norm.x*3.5+norm.y*2.2+n2*4.0)*3.14159);vec3 chrome=mix(u_colorB,u_colorA,clamp(band*0.7+diff*0.35,0.0,1.0))+vec3(1.0)*spec*0.65;vec4 src=sampleSrc(v_uv+norm.xy*0.04*u_refraction);gl_FragColor=vec4(clamp(mix(src.rgb,mix(chrome,chrome*(0.55+luma(src.rgb)*0.8),u_hasTex*0.45),u_intensity),0.0,1.0),u_hasTex>0.5?src.a:1.0);}",
    "gem-smoke": PREAMBLE + "\nvoid main(){vec2 p=v_uv*(3.0*max(0.3,u_scale));float t=u_time*0.55;float q=fbm(p+vec2(t*0.22,t*0.16));float r=fbm(p*1.3+vec2(q*2.1-t*0.3,q*1.4));float facet=floor((q+r)*5.0)/5.0;vec3 prism=mix(u_colorB,u_colorA,clamp(mix(r,facet,0.35*u_refraction)*1.25,0.0,1.0))+vec3(0.18,0.06,0.25)*sin((q*8.0+v_uv.x*3.0)*3.14159)*u_intensity+(hash21(v_uv*u_res+t)-0.5)*0.12*u_grain;vec4 src=sampleSrc(v_uv+(vec2(q,r)-0.5)*0.03*u_refraction);gl_FragColor=vec4(clamp(u_hasTex>0.5?mix(src.rgb,src.rgb*0.6+prism*0.72,u_intensity):mix(src.rgb,prism,u_intensity),0.0,1.0),u_hasTex>0.5?src.a:1.0);}"
  };

  function hexVec3(h){
    var m=/^#?([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})/i.exec((h||"").trim());
    return m ? [parseInt(m[1],16)/255, parseInt(m[2],16)/255, parseInt(m[3],16)/255] : [1,1,1];
  }

  var host = document.createElement("div");
  host.id = "weft-shader-overlay";
  host.style.cssText = "position:absolute;left:0;top:0;width:100%;height:100%;pointer-events:none;z-index:2147483000;";
  document.body.appendChild(host);

  var glC = document.createElement("canvas");
  var gl = glC.getContext("webgl",{alpha:true,premultipliedAlpha:false,preserveDrawingBuffer:true});
  var progs = {}, buf = null;
  if (gl) {
    buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1,-1,1,-1,-1,1,1,1]), gl.STATIC_DRAW);
  }
  function getProg(id){
    if (!gl || !FRAGS[id]) return null;
    if (progs[id]) return progs[id];
    function comp(tp,s){var sh=gl.createShader(tp);gl.shaderSource(sh,s);gl.compileShader(sh);return gl.getShaderParameter(sh,gl.COMPILE_STATUS)?sh:null;}
    var vs=comp(gl.VERTEX_SHADER,VERT), fs=comp(gl.FRAGMENT_SHADER,FRAGS[id]);
    if (!vs||!fs) return null;
    var p=gl.createProgram();gl.attachShader(p,vs);gl.attachShader(p,fs);gl.linkProgram(p);
    if (!gl.getProgramParameter(p,gl.LINK_STATUS)) return null;
    progs[id]=p; return p;
  }

  var instances = [];

  function renderOne(el, spec) {
    var r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return Promise.resolve();
    var c = document.createElement("canvas");
    var w = Math.max(2, Math.round(r.width)), h = Math.max(2, Math.round(r.height));
    var cs = getComputedStyle(el);
    c.width = w; c.height = h;
    c.style.cssText = "position:absolute;left:"+(r.left+window.scrollX)+"px;top:"+(r.top+window.scrollY)+"px;width:"+w+"px;height:"+h+"px;border-radius:"+(cs.borderRadius||"0")+";opacity:"+(cs.opacity||"1")+";";
    host.appendChild(c);
    var ctx = c.getContext("2d");
    var par = spec.params || {};
    var prog = getProg(spec.preset);
    if (!gl || !prog) {
      if (ctx) {
        var g = ctx.createLinearGradient(0,0,w,h);
        g.addColorStop(0, par.colorA || "#4f46e5");
        g.addColorStop(1, par.colorB || "#06b6d4");
        ctx.fillStyle = g;
        ctx.globalAlpha = Math.max(0.15, (par.intensity != null ? par.intensity : 80)/100);
        ctx.fillRect(0,0,w,h);
      }
      return Promise.resolve();
    }
    var srcImg = el.tagName === "IMG" ? el.getAttribute("src") : "";
    if (!srcImg) {
      var m = /url\(\s*["']?([^"')]+)["']?\s*\)/i.exec(cs.backgroundImage || "");
      if (m) srcImg = m[1];
    }
    var texReady = null;
    function draw(texEl, timeSec) {
      if (texEl !== undefined) texReady = texEl;
      var tVal = (timeSec != null ? timeSec : 0) * (par.speed != null ? par.speed : 1);
      glC.width = w; glC.height = h;
      gl.viewport(0,0,w,h);
      gl.clearColor(0,0,0,0); gl.clear(gl.COLOR_BUFFER_BIT);
      gl.useProgram(prog);
      gl.bindBuffer(gl.ARRAY_BUFFER, buf);
      var loc = gl.getAttribLocation(prog,"a_pos");
      gl.enableVertexAttribArray(loc); gl.vertexAttribPointer(loc,2,gl.FLOAT,false,0,0);
      var hasTex = 0;
      if (texReady) {
        var tx = gl.createTexture();
        gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, tx);
        gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, 1);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
        try { gl.texImage2D(gl.TEXTURE_2D,0,gl.RGBA,gl.RGBA,gl.UNSIGNED_BYTE,texReady); hasTex=1; } catch(e){}
      }
      var cA = hexVec3(par.colorA || "#ffffff"), cB = hexVec3(par.colorB || "#000000");
      gl.uniform1i(gl.getUniformLocation(prog,"u_tex"), 0);
      gl.uniform1f(gl.getUniformLocation(prog,"u_hasTex"), hasTex);
      gl.uniform2f(gl.getUniformLocation(prog,"u_res"), w, h);
      gl.uniform1f(gl.getUniformLocation(prog,"u_time"), tVal);
      gl.uniform1f(gl.getUniformLocation(prog,"u_intensity"), (par.intensity!=null?par.intensity:80)/100);
      gl.uniform1f(gl.getUniformLocation(prog,"u_scale"), par.scale!=null?par.scale:1.2);
      gl.uniform1f(gl.getUniformLocation(prog,"u_grain"), (par.grain!=null?par.grain:20)/100);
      gl.uniform1f(gl.getUniformLocation(prog,"u_refraction"), (par.refraction!=null?par.refraction:35)/100);
      gl.uniform1f(gl.getUniformLocation(prog,"u_seed"), par.seed!=null?par.seed:7);
      gl.uniform3f(gl.getUniformLocation(prog,"u_colorA"), cA[0], cA[1], cA[2]);
      gl.uniform3f(gl.getUniformLocation(prog,"u_colorB"), cB[0], cB[1], cB[2]);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      if (ctx) { ctx.clearRect(0,0,w,h); ctx.drawImage(glC, 0, 0, w, h); }
    }
    instances.push({ draw: draw });
    if (srcImg) {
      return new Promise(function(res){
        var im = new Image();
        if (/^https?:/i.test(srcImg)) im.crossOrigin = "anonymous";
        im.onload = function(){ draw(im, 0); res(); };
        im.onerror = function(){ draw(null, 0); res(); };
        im.src = srcImg;
      });
    }
    draw(null, 0);
    return Promise.resolve();
  }

  var jobs = [];
  targets.forEach(function(el){
    try {
      var spec = JSON.parse(el.getAttribute("data-weft-shader") || "");
      if (spec && !spec.hidden && spec.preset) jobs.push(renderOne(el, spec));
    } catch(e){}
  });
  window.__weftSetShaderTime = function(sec){
    for (var i = 0; i < instances.length; i++) instances[i].draw(undefined, sec);
  };
  window.__weftShadersReady = Promise.all(jobs).then(function(){ return true; });
})();`

// HasShaderAttr reports whether the exported markup includes any shader layer attribute.
func HasShaderAttr(html string) bool {
	return strings.Contains(html, `data-weft-shader="`)
}

// ShaderRuntimeScriptTag wraps ShaderRuntimeScript inside a deferred <script> tag when active shaders are present.
func ShaderRuntimeScriptTag() string {
	return "<script>\n" + ShaderRuntimeScript + "\n</script>"
}
