# Puts the font and the licenses into page.html and writes assets/index.html. "python3 make.py sounds" also makes the sounds again (needs ffmpeg).
import base64,html,os,re,sys,wave,math,array,subprocess
os.chdir(os.path.dirname(os.path.abspath(__file__)))
R={'latin':'U+0000-00FF,U+2000-206F','latin-ext':'U+0100-02BA'}
font=lambda k:base64.b64encode(open('fonts/manrope-%s-wght-normal.woff2'%k,'rb').read()).decode()
css=''.join("@font-face{font-family:Manrope;font-weight:200 800;src:url(data:font/woff2;base64,%s) format('woff2');unicode-range:%s}\n"%(font(k),r) for k,r in R.items())
page=open('page.html',encoding='utf-8').read()
assert page.count('/*FONTS*/')==1 and page.count('<!--LICENSES-->')==1
# the notices without their Markdown signs; the PC program shows the same file
lic=re.sub(r'(?m)^#+ |^```\n|\*\*|`','',open('../THIRD-PARTY-NOTICES.md',encoding='utf-8').read())+'\n'+open('../LICENSE',encoding='utf-8').read()
open('../pc/licenses.txt','w',encoding='utf-8',newline='\n').write(lic)
open('assets/index.html','w',encoding='utf-8',newline='\n').write(page.replace('/*FONTS*/',css).replace('<!--LICENSES-->',html.escape(lic)))
if 'sounds' not in sys.argv: sys.exit()
# the sounds: a soft bell chime with four notes for prayers, and two low, softer notes for the focus timer
sr=44100
def sound(name,secs,notes,parts,rise,level):
    N=int(sr*secs);b=array.array('d',[0]*N)
    for t0,f in notes:
        for h,a,dec in parts:
            for i in range(int(t0*sr),N):
                t=(i-int(t0*sr))/sr;b[i]+=a*math.exp(-dec*t)*min(1,t/rise)*math.sin(2*math.pi*f*h*t)
    pk=max(map(abs,b));p='%s.wav'%name;w=wave.open(p,'wb');w.setnchannels(1);w.setsampwidth(2);w.setframerate(sr)
    w.writeframes(array.array('h',[int(x/pk*level*32767*min(1,(N-i)/(sr*.5))) for i,x in enumerate(b)]).tobytes());w.close()
    subprocess.run(['ffmpeg','-y','-loglevel','error','-i',p,'-c:a','libvorbis','-q:a','4','res/raw/%s.ogg'%name],check=True);os.remove(p)
sound('chime',5.5,((0,523.25),(.55,659.25),(1.1,783.99),(1.9,659.25)),((1,1,1.1),(2,.35,2.2),(3,.12,3.5),(4.2,.05,6)),.012,.75)
sound('focus',2.6,((0,392),(.45,293.66)),((1,1,2),(2,.12,4)),.05,.4)
