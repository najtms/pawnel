/* Living weather for Pawnel. One file, no libraries.
   Load it at the end of <body>. Then tell it the weather:
     Weather.set({temp: 3, code: 95, day: true, wind: 20})   from open-meteo: temperature_2m, weather_code, is_day, wind_speed_10m
     Weather.set(null)                                       weather not known or too old: the sky is empty
   wind may be left out. It passes the weather on to cats.js when that is loaded.
   Try it:  Weather.set({code:95})   Weather.strike() */
(function(){
'use strict'
// ---------- change these as you like ----------
var SET={
  sky:264,               // how far down the weather reaches, in layout units (the page is 1117 wide). Ends above the Spotify card
  full:false,            // true: rain and snow fall over the whole screen, behind the cards
  move:40,               // seconds of rain or snow ...
  rest:20,               // ... then seconds without, only the clouds drift. 0 = never rest
  flash:.42,             // how strongly lightning lights the whole screen by day, 0 to 1. 0 = no flash
  flashNight:.26,        // the same at night
  strikes:[7,16],        // seconds between two strikes, a random time from the first to the second
  splash:'.pr',          // drops splash on the top edge of this card
  hideWhen:['#set','#dark'] // no drawing while one of these is open
}
// ----------------------------------------------
var W=1117,H=667,S=1,D=document,still=matchMedia('(prefers-reduced-motion: reduce)')
var cv=D.createElement('canvas'),g=cv.getContext('2d'),fl=D.createElement('div')
cv.setAttribute('aria-hidden','true');fl.setAttribute('aria-hidden','true')
cv.style.cssText='position:fixed;left:0;top:0;width:100%;height:100%;pointer-events:none;transition:opacity .5s'
fl.style.cssText='position:fixed;left:0;top:0;width:100%;height:100%;pointer-events:none;z-index:7;opacity:0;display:none'
D.body.insertBefore(cv,D.body.firstChild);D.body.appendChild(fl)

var now=null,sc=null,clouds=[],drops=[],flakes=[],hail=[],splashes=[],stars=[],fogs=[],art={},ledge=null
var time=0,last=0,timer=0,amount=0,bolt=null,nextStrike=0,swap=0
var rnd=function(a,b){return a+Math.random()*(b-a)}
var clamp=function(v){return v<0?0:v>1?1:v}
function make(w,h,draw){var c=D.createElement('canvas');c.width=Math.ceil(w*S);c.height=Math.ceil(h*S);var x=c.getContext('2d');x.scale(S,S);draw(x);return{c:c,w:w,h:h}}

// What each weather code looks like. Codes that are not listed draw nothing.
function scene(w){var c=w.code,s={clouds:0,dark:0,rain:0,snow:0,hail:0,fog:0,storm:false,orb:false,day:w.day}
  var by=function(a,b,d){var k=c%10;return k<=1?a:k<=3?b:d}
  if(c===0){s.orb=true}
  else if(c===1){s.orb=true;s.clouds=2}
  else if(c===2){s.orb=true;s.clouds=4}
  else if(c===3)s.clouds=8
  else if(c===45||c===48){s.fog=1;s.clouds=2}
  else if(c>=51&&c<=57){s.clouds=7;s.dark=.3;s.rain=by(.3,.42,.55);s.fine=true}
  else if(c>=61&&c<=67){s.clouds=8;s.dark=.6;s.rain=by(.55,.8,1)}
  else if(c>=71&&c<=77){s.clouds=7;s.dark=.2;s.snow=c===77?.4:by(.5,.75,1)}
  else if(c>=80&&c<=82){s.clouds=7;s.dark=.6;s.rain=c===80?.6:c===81?.85:1}
  else if(c===85||c===86){s.clouds=7;s.dark=.3;s.snow=c===85?.6:1}
  else if(c>=95&&c<=99){s.clouds=9;s.dark=1;s.rain=.95;s.storm=true;if(c>95)s.hail=c===99?1:.5}
  else return null
  s.wind=w.wind==null?12:Math.min(70,Math.max(0,w.wind))
  return s}

// ---------- pictures, drawn once ----------
// Each cloud is a flat base with round bumps, like the clouds the app already has: x, y, radius.
var SHAPES=[
  [240,124,[[38,86,38],[96,62,62],[162,74,46],[203,87,37]]],
  [200,96,[[30,66,30],[74,48,48],[128,42,42],[168,64,32]]],
  [300,132,[[40,92,40],[104,66,60],[176,56,56],[232,82,44],[264,96,36]]],
  [150,72,[[24,48,24],[62,36,36],[104,44,28],[128,50,22]]]]
var mix=function(a,b,t){return'rgb('+a.map(function(v,i){return Math.round(v+(b[i]-v)*t)}).join()+')'}
function cloud(shape,top,low){return make(shape[0],shape[1],function(x){
  var b=shape[2],h=shape[1],f=b[0],l=b[b.length-1],q=x.createLinearGradient(0,0,0,h);q.addColorStop(0,top);q.addColorStop(1,low)
  x.fillStyle=q;x.beginPath()
  b.forEach(function(c){x.moveTo(c[0]+c[2],c[1]);x.arc(c[0],c[1],c[2],0,7)})
  x.rect(f[0],f[1],l[0]-f[0],h-f[1]);x.fill()})}
function pictures(){var d=sc.dark,n=sc.day?0:1
  art={cloud:[0,1,2].map(function(z){           // z: 0 far, 1 middle, 2 near
    var top=[[38,43,50],[49,55,64],[62,70,81]][z],low=[[27,30,35],[34,38,44],[41,46,54]][z],t2=[[30,32,42],[38,41,54],[47,51,67]][z],l2=[[22,23,30],[27,29,38],[32,35,45]][z]
    top=top.map(function(v,i){return(v+(t2[i]-v)*d)*(1-.14*n)});low=low.map(function(v,i){return(v+(l2[i]-v)*d)*(1-.1*n)})
    return SHAPES.map(function(s){return cloud(s,mix(top,top,0),mix(low,low,0))})})}
  if(sc.storm)art.lit=SHAPES.map(function(s){return cloud(s,'rgb(168,186,226)','rgb(84,96,134)')})
  if(sc.orb)art.orb=sc.day?make(300,300,function(x){
      var q=x.createRadialGradient(150,150,30,150,150,150);q.addColorStop(0,'rgba(246,207,122,.34)');q.addColorStop(.45,'rgba(246,207,122,.09)');q.addColorStop(1,'rgba(246,207,122,0)')
      x.fillStyle=q;x.fillRect(0,0,300,300);x.fillStyle='#F3CF85';x.beginPath();x.arc(150,150,42,0,7);x.fill()})
    :make(300,300,function(x){
      x.fillStyle='#DDE2EA';x.beginPath();x.arc(150,150,42,0,7);x.fill()
      x.globalCompositeOperation='destination-out';x.beginPath();x.arc(170,137,37,0,7);x.fill()
      x.globalCompositeOperation='destination-over';var q=x.createRadialGradient(150,150,20,150,150,140);q.addColorStop(0,'rgba(190,205,235,.16)');q.addColorStop(1,'rgba(190,205,235,0)');x.fillStyle=q;x.fillRect(0,0,300,300)})
  if(sc.fog)art.fog=make(700,90,function(x){x.translate(350,45);x.scale(1,.125)
    var q=x.createRadialGradient(0,0,0,0,0,350);q.addColorStop(0,'rgba(170,180,194,.34)');q.addColorStop(.5,'rgba(170,180,194,.17)');q.addColorStop(1,'rgba(170,180,194,0)');x.fillStyle=q;x.fillRect(-350,-360,700,720)})
  if(sc.snow)art.flake=make(16,16,function(x){var q=x.createRadialGradient(8,8,0,8,8,8);q.addColorStop(0,'rgba(236,241,248,1)');q.addColorStop(.45,'rgba(236,241,248,.85)');q.addColorStop(1,'rgba(236,241,248,0)');x.fillStyle=q;x.fillRect(0,0,16,16)})
  var low=floor(),q=g.createLinearGradient(0,low-74,0,low);q.addColorStop(0,'rgba(0,0,0,0)');q.addColorStop(1,'#000');art.fade=q
  q=g.createLinearGradient(0,0,0,SET.sky);var tint=sc.storm?'72,74,120':sc.day?'86,118,156':'64,78,124';q.addColorStop(0,'rgba('+tint+','+(sc.fog?.14:.2)+')');q.addColorStop(1,'rgba('+tint+',0)');art.wash=q}
var floor=function(){return SET.full?H:Math.min(H,SET.sky)}

function fill(){var i,n=sc.clouds,few=n<5,wide=W+340
  clouds=[]
  for(i=0;i<n;i++){var z=few?1+i%2:i%3,k=few?[.85,.62,.8,.55][i]:[.95,1.05,.98][z]*rnd(.9,1.12),sh=few?[1,3,1,3][i]:(i*5+z)%4,h=SHAPES[sh][1]*k
    clouds.push({z:z,s:sh,k:k,x:few?[518,60,820,250][i]:(i+.5)/n*wide-300+rnd(-40,40),y:few?[196,128,150,96][i]-h:[128,164,200][z]+rnd(-10,14)-h,v:[3.5,6,9][z]})}
  clouds.sort(function(a,b){return a.z-b.z})
  drops=[];var many=Math.round((sc.fine?110:130)*sc.rain*(SET.full?1.9:1))
  for(i=0;i<many;i++){var q=i%3;drops.push({z:q,x:rnd(0,W+160),y:rnd(-40,floor()),v:(sc.fine?[250,310,370]:[430,560,700])[q]*rnd(.9,1.1)})}
  flakes=[];many=Math.round(95*sc.snow*(SET.full?1.9:1))
  for(i=0;i<many;i++){var r=rnd(0,1);flakes.push({x:rnd(-40,W+40),y:rnd(-20,floor()),r:2.2+r*r*4.6,v:20+r*34,a:.4+r*.5,p:rnd(0,6.3),w:rnd(.5,1.2)})}
  hail=[];for(i=0;i<Math.round(16*sc.hail);i++)hail.push({x:rnd(0,W),y:rnd(-300,0),v:rnd(620,760)})
  stars=[];if(sc.orb&&!sc.day)for(i=0;i<(few&&n?20:38);i++)stars.push({x:rnd(12,W-12),y:rnd(6,SET.sky-46),r:rnd(.8,1.9),p:rnd(0,6.3),w:rnd(.5,1.5)})
  fogs=[];if(sc.fog)for(i=0;i<8;i++)fogs.push({x:rnd(-500,W),y:36+i*27,v:(i%2?1:-1)*rnd(5,12),k:rnd(.9,1.5),p:rnd(0,6.3)})
  splashes=[]}

// ---------- lightning ----------
function strike(){if(!sc||still.matches||blocked())return false
  if(!art.lit)art.lit=SHAPES.map(function(s){return cloud(s,'rgb(168,186,226)','rgb(84,96,134)')})
  var from=clouds.filter(function(o){var m=o.x+SHAPES[o.s][0]*o.k/2;return m>345&&m<600}).pop() // it comes out of a cloud when one is there
  var x=from?from.x+SHAPES[from.s][0]*from.k/2:rnd(395,600),y=from?from.y+SHAPES[from.s][1]*from.k-14:-6,main=[[x,y]],arms=[],dir=rnd(-.35,.35)
  while(y<H+20){var st=rnd(13,34);y+=st;x+=st*dir+rnd(-17,17);x=Math.max(330,Math.min(612,x));main.push([x,y])
    if(arms.length<5&&y<H*.62&&Math.random()<.24){var a=[[x,y]],ax=x,ay=y,s=Math.random()<.5?-1:1,m=3+Math.random()*5|0;while(m--){ax+=s*rnd(8,27);ay+=rnd(9,27);a.push([ax,ay])}arms.push(a)}}
  bolt={t:0,x:main[0][0],main:main,arms:arms}
  var c=(bolt.x/W*100).toFixed(1)
  fl.style.background='radial-gradient(ellipse 75% 95% at '+c+'% 18%,rgb(214,226,255),rgba(168,188,236,.62) 55%,rgba(140,160,216,.42))'
  fl.style.display='block'
  try{D.dispatchEvent(new CustomEvent('weather:strike',{detail:{x:bolt.x/W}}))}catch(e){}
  if(!timer)wake();return true}
// Two soft pulses, never more than two in a second: fast flicker is unpleasant and can be harmful.
function glow(t){return t<.05?t/.05:t<.17?1-.78*(t-.05)/.12:t<.25?.22+.5*(t-.17)/.08:t<1.05?.72*Math.pow(1-(t-.25)/.8,2):0}
function line(p,upto){g.beginPath();g.moveTo(p[0][0],p[0][1]);for(var i=1;i<p.length*upto;i++)g.lineTo(p[i][0],p[i][1]);g.stroke()}

// ---------- one picture ----------
function draw(dt){var i,o,low=floor(),L=bolt?glow(bolt.t):0,slant=(sc.wind-4)/230,a
  g.setTransform(S,0,0,S,0,0);g.globalCompositeOperation='source-over';g.globalAlpha=1
  g.clearRect(0,0,W,H+1) // all of it: what is left over adds up to a bright line
  g.fillStyle=art.wash;g.fillRect(0,0,W,SET.sky)
  for(i=0;i<stars.length;i++){o=stars[i];g.globalAlpha=.3+.5*(.5+.5*Math.sin(time*o.w+o.p));g.fillStyle='#DDE2EA';g.beginPath();g.arc(o.x,o.y,o.r,0,7);g.fill()}
  if(sc.orb){var ox=512,oy=126
    if(sc.day){g.save();g.translate(ox,oy);g.rotate(time*.05);g.strokeStyle='#F3CF85';g.lineWidth=5;g.lineCap='round'
      for(i=0;i<10;i++){g.rotate(Math.PI/5);var e=3*Math.sin(time*.9+i*1.9);g.globalAlpha=.62;g.beginPath();g.moveTo(0,-57);g.lineTo(0,-69-e);g.stroke()}
      g.restore();g.globalAlpha=.86+.14*Math.sin(time*.7)}else g.globalAlpha=1
    g.drawImage(art.orb.c,ox-150,oy-150,300,300)}
  for(i=0;i<clouds.length;i++){o=clouds[i];
    if(i===0||clouds[i-1].z!==o.z)if(o.z===2)fall(dt,slant)
    if(dt)o.x+=o.v*(.55+sc.wind/28)*dt;var p=art.cloud[o.z][o.s],w=p.w*o.k,h=p.h*o.k;if(o.x>W+20)o.x=-w-rnd(20,90)
    g.globalAlpha=1;g.drawImage(p.c,o.x,o.y,w,h)
    if(L>.01){a=Math.max(0,1-Math.abs(o.x+w/2-bolt.x)/520);a=L*(.18+.72*a*a);g.globalAlpha=a;g.drawImage(art.lit[o.s].c,o.x,o.y,w,h)}}
  for(i=0;i<fogs.length;i++){o=fogs[i];o.x+=o.v*dt;w=700*o.k;if(o.v>0&&o.x>W)o.x=-w;if(o.v<0&&o.x<-w)o.x=W
    g.globalAlpha=.72+.28*Math.sin(time*.25+o.p);g.drawImage(art.fog.c,o.x,o.y,w,90)}
  g.globalAlpha=1;g.globalCompositeOperation='destination-out';g.fillStyle=art.fade;g.fillRect(0,low-74,W,H);g.globalCompositeOperation='source-over'
  if(bolt){var b=bolt,grow=clamp(b.t/.05);a=b.t<.3?Math.min(1,.45+L):clamp(1-(b.t-.3)/.35)
    if(a>0){g.lineJoin='round';g.lineCap='round'
      var pass=[['#8FA8F0',15,.13],['#A9BEF8',7,.3],['#F4F7FF',2.6,1]]
      for(i=0;i<3;i++){g.strokeStyle=pass[i][0];g.globalAlpha=pass[i][2]*a;g.lineWidth=pass[i][1];line(b.main,grow)
        g.lineWidth=pass[i][1]*.5;g.globalAlpha=pass[i][2]*a*.7;if(grow===1)b.arms.forEach(function(q){line(q,1)})}}
    b.t+=dt;fl.style.opacity=(L*(sc.day?SET.flash:SET.flashNight)).toFixed(3)
    if(b.t>1.05){bolt=null;fl.style.opacity=0;fl.style.display='none'}}
  g.globalAlpha=1}
function hit(o){return ledge&&!SET.full&&o.x>ledge.l&&o.x<ledge.r&&o.y>=ledge.t}
function fall(dt,slant){var i,z,o,low=floor(),k=amount
  if(k>.01&&drops.length){g.lineCap='round'
    for(z=0;z<3;z++){g.beginPath();g.strokeStyle=['#6F7F96','#8799B3','#A9BAD2'][z];g.globalAlpha=[.32,.42,.54][z]*k;g.lineWidth=(sc.fine?[1,1.2,1.4]:[1.2,1.6,2.1])[z]
      var len=(sc.fine?[8,10,12]:[15,21,28])[z]
      for(i=z;i<drops.length;i+=3){o=drops[i];o.y+=o.v*dt;o.x-=o.v*slant*dt
        if(hit(o)){if(o.y<ledge.t+40&&splashes.length<9&&Math.random()<.4)splashes.push({x:o.x,t:0,s:.7+z*.25});o.y=low+99}
        if(o.y>low+len){o.y=rnd(-70,-10);o.x=rnd(0,W+low*slant);continue}
        g.moveTo(o.x,o.y);g.lineTo(o.x+len*slant,o.y-len)}
      g.stroke()}
    if(splashes.length){g.beginPath();g.strokeStyle='#A9BAD2';g.lineWidth=1.5;g.globalAlpha=.6*k
      splashes=splashes.filter(function(s){s.t+=dt;return s.t<.24})
      splashes.forEach(function(s){var u=s.t/.24,d=(2+9*u)*s.s,y=ledge.t-1-9*s.s*Math.sin(u*3.1);g.moveTo(s.x-d,y);g.lineTo(s.x-d-1.5,y-1.5);g.moveTo(s.x+d,y);g.lineTo(s.x+d+1.5,y-1.5)});g.stroke()}}
  if(k>.01&&hail.length){g.fillStyle='#DCE5F2';g.globalAlpha=.85*k;g.beginPath()
    hail.forEach(function(o){o.y+=o.v*dt;o.x-=o.v*slant*dt;if(o.y>low||hit(o)){o.y=rnd(-260,-10);o.x=rnd(0,W+60)}g.moveTo(o.x+2.8,o.y);g.arc(o.x,o.y,2.8,0,7)});g.fill()}
  if(k>.01)for(i=0;i<flakes.length;i++){o=flakes[i];o.y+=o.v*dt;o.x+=(Math.sin(time*o.w+o.p)*13-sc.wind*.9*(.4+o.r/9))*dt
    if(o.y>low+8||hit(o)){o.y=rnd(-26,-8);o.x=rnd(-20,W+80)}if(o.x<-20)o.x=W+18
    g.globalAlpha=o.a*k;g.drawImage(art.flake.c,o.x-o.r,o.y-o.r,o.r*2,o.r*2)}}

// ---------- clock: as few pictures a second as the scene needs ----------
var open=function(e){return e&&!e.hidden&&getComputedStyle(e).display!=='none'}
var blocked=function(){return D.hidden||SET.hideWhen.some(function(s){return open(D.querySelector(s))})}
var wet=function(){return drops.length||flakes.length||hail.length}
function measure(){var e=D.querySelector(SET.splash),r=e&&e.getBoundingClientRect(),u=W/innerWidth;ledge=r&&r.width?{l:r.left*u+14,r:r.right*u-14,t:r.top*u}:null}
function step(){timer=0;if(!sc)return
  if(blocked()){last=0;bolt=null;fl.style.display='none';fl.style.opacity=0;timer=setTimeout(step,1000);return}
  var t=performance.now(),dt=last?Math.min(.1,(t-last)/1000):0;last=t;time+=dt
  var spell=!SET.rest||time%(SET.move+SET.rest)<SET.move
  if(wet())amount+=((spell?1:0)-amount)*Math.min(1,dt*1.4)
  if(sc.storm&&!bolt&&time>nextStrike&&spell){strike();nextStrike=time+rnd(SET.strikes[0],SET.strikes[1])}
  draw(dt)
  // 60 a second for the blink of a strike, 30 for rain and snow, 15 when only clouds, sun or stars move
  if(bolt)timer=requestAnimationFrame(tick)||1
  else timer=setTimeout(step,Math.max(4,(wet()&&(spell||amount>.02)?33:66)-(performance.now()-t)))}
function tick(){step()}
function stop(){if(timer){clearTimeout(timer);cancelAnimationFrame(timer)}timer=0;last=0}
function wake(){stop();if(!sc)return
  if(still.matches){amount=1;draw(0);return}
  step()}
function size(){var r=Math.min(1600,innerWidth*(window.devicePixelRatio||1));S=r/W;H=innerHeight/innerWidth*W
  cv.width=Math.round(r);cv.height=Math.round(H*S);measure()}
function build(){size();if(!sc)return;pictures();fill()}
function begin(){sc=now&&scene(now);time=0;amount=0;bolt=null;fl.style.display='none';fl.style.opacity=0;nextStrike=2.5;stop();build();if(sc)wake();else g.clearRect(0,0,W,H);cv.style.opacity=1}

function set(w){var was=now
  now=w&&w.code!=null?{temp:w.temp,code:+w.code,day:w.day!==false&&w.day!==0,wind:w.wind==null?null:+w.wind}:null
  if(window.Cats&&Cats.weather)Cats.weather(w)
  if(was&&now&&was.code===now.code&&was.day===now.day){if(sc&&now.wind!=null)sc.wind=Math.min(70,Math.max(0,now.wind));return} // same weather: keep it moving
  clearTimeout(swap);cv.style.opacity=0;swap=setTimeout(begin,was?450:0)}
var rs=0;addEventListener('resize',function(){clearTimeout(rs);rs=setTimeout(function(){build();wake()},150)})
D.addEventListener('visibilitychange',function(){if(!D.hidden)wake()})
window.Weather={settings:SET,set:set,strike:strike,refresh:function(){build();wake()}}
})()
