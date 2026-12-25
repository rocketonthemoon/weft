"""python3 build.py OUTDIR  -> writes the ten screens"""
import json,os,sys,glob
H=os.path.dirname(os.path.abspath(__file__));O=sys.argv[1];os.makedirs(O,exist_ok=True)
R=lambda p:open(os.path.join(H,p)).read() if os.path.exists(os.path.join(H,p)) else ''
P=lambda n:R('parts/'+n)
S=lambda k,b:f'<sc-if value="{{{{ {k} }}}}" hint-placeholder-val="{{{{ false }}}}">{b}</sc-if>'
home=P('1-home.html').replace('<!--2-start-->',P('2-start.html'))
live=P("10-frame.html").replace("<!--11-panes-->",P("11-panes.html").replace("<!--9-review-->",P("9-review.html")))+P('3-pages.html')+P('6-ask-rect.html')+P('4-page.html')+'<aside class="rs">'+P('7-tabs.html')+P('5-edit.html')+P('7-chat.html')+P('6-ask.html')+'</aside>'
body=f'<div style="{{{{ root }}}}" class="root">{S("homeOn","<main class=hm>"+home+"</main>")}{S("live","<main class=main>"+live+"</main>"+P("8-panel.html").replace("<!--9-diff-->",P("9-diff.html")).replace("<!--9-review-->",P("9-diff.html")))}</div>'
css=R('shared.css')+'\n'+R('tokens.css')+'\n'+R('vsc.css')+'\n'+'\n'.join(P(f'{i}.css') for i in range(1,12))
import re
def icon(m):
    f=R('lib/codicons/'+m[1]+'.svg')
    if not f: raise SystemExit('no codicon '+m[1])
    v=re.search(r'viewBox="([^"]+)"',f)[1]; inner=re.search(r'<svg[^>]*>(.*)</svg>',f,re.S)[1]
    return f'<svg aria-hidden="true" width="16" height="16" viewBox="{v}" fill="currentColor" style="flex:none">{inner.strip()}</svg>'
body=re.sub(r'\[\[([a-z0-9-]+)\]\]',icon,body)
js=R('logic.js');fs=[];ini={}
for i in range(1,12):
    t=P(f'{i}.js').strip()
    if t: fs.append(f'(({t}).vars||(()=>({{}})))')
js=js.replace('PARTS','['+','.join(fs)+']')
for m in json.load(open(H+'/screens.json')):
    extra=''.join(f'...(({P(f"{i}.js").strip()}).state||{{}}),' for i in range(1,12) if P(f'{i}.js').strip())
    st='{'+extra+'...'+json.dumps(m['state'])+'}'
    open(f"{O}/{m['name']}.dc.html",'w').write(f'''<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<!-- Icons: Codicons by Microsoft, CC BY 4.0 -->
<title>{m['title']}</title>
<script src="./support.js"></script>
</head>
<body>
<x-dc>
<helmet>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600&amp;family=Instrument+Sans:wght@400;500&amp;family=Geist:wght@400;600;700&amp;family=Geist+Mono:wght@400;500&amp;display=swap">
<style>
{css}
</style>
</helmet>
{body}
</x-dc>
<script type="text/x-dc" data-dc-script data-props='{json.dumps({"$preview":{"width":1440,"height":900}})}'>
{js.replace('INIT',st)}
</script>
</body>
</html>
''')
