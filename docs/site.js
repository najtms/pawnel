(function(){
'use strict'
var still=matchMedia('(prefers-reduced-motion: reduce)')
var $=function(id){return document.getElementById(id)}
// Runs f(true) when e comes into view and f(false) when it leaves.
var watch=function(e,f){new IntersectionObserver(function(l){f(l[l.length-1].isIntersecting)}).observe(e)}

// ----- the video: plays only while it is in view, and never by itself with reduced motion -----
var video=$('video'),play=$('play'),wanted=!still.matches,seen=false
function sync(){
  play.textContent=wanted?'Pause video':'Play video'
  if(wanted&&seen)video.play().catch(function(e){if(e.name==='NotAllowedError'){wanted=false;sync()}})
  else video.pause()
}
video.onplaying=function(){video.className='on'}
video.controls=false;play.hidden=false
play.onclick=function(){wanted=!wanted;sync()}
watch(video,function(v){seen=v;sync()})

// ----- the cats: they walk side by side along the card, sit for a while, and walk on -----
// The frames of the two sitting pictures, from SHEETS in android/assets/cats.js.
var SIT=[[0,1,2,3,4,5,6,7,8,8,8,8,8,7,6,5,9,10,2,1,0,11,12,13,14,15,16,17,18,19,19,19,18,20,21,22,23,24,25,26,27,28,29,30,31,32,6,7,8,8,8,8,8,7,6,5,9,10,2,1,0,11,33,34,14,15,35,36,37,38,39,39,37,17,40,41,14,13,12,11],
[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,17,17,16,15,14,13,18,19,10,20,21,7,6,5,4,3,22,23,24,24,24,24,24,23,22,25,26,27,28,29,30,31,10,11,18,32,14,15,16,17,17,17,16,15,14,13,12,11,10,20,21,7,6,5,4,3,2,1,0,0,0,0]]
var box=$('cats'),cats=box.children,rest=$('rest'),x=0,to=0,tick=0,sit=0,walking=!still.matches,near=false,timer=0
function room(){return Math.max(0,box.parentNode.clientWidth-box.offsetWidth-40)}
function draw(){
  box.style.transform='translateX('+x+'px)'
  for(var i=0;i<2;i++){
    cats[i].classList.toggle('walks',!sit)
    // A walk has 8 frames; to the left they start at 30. The second cat is 3 frames behind.
    cats[i].style.backgroundPositionY=-90*(sit?SIT[i][tick%80]:(to<x?30:0)+(tick+i*5)%8)+'px'
    cats[i].style.transform=i&&sit?'translateX(12px)':'' // it sits 6 drawn pixels further left in its picture
  }
}
function step(){
  tick++
  if(sit){if(!--sit){tick=0;do to=2*Math.floor(Math.random()*(room()/2+1));while(Math.abs(to-x)<Math.min(80,room()/2))}}
  else if(x===to){sit=40+Math.round(Math.random()*40);tick=0}
  else x+=to>x?2:-2
  draw()
}
function go(){
  clearInterval(timer)
  rest.hidden=still.matches
  rest.textContent=walking?'Stop the cats':'Let the cats walk'
  if(walking&&near&&!still.matches)timer=setInterval(step,80)
  else if(!walking||still.matches){sit=sit||1;tick=0;draw()}
}
rest.onclick=function(){walking=!walking;go()}
watch(box.parentNode,function(v){near=v;go()})
addEventListener('resize',function(){var m=2*Math.floor(room()/2);x=Math.min(x,m);to=Math.min(to,m);draw()})
still.addEventListener('change',function(){if(still.matches){wanted=false;sync()}walking=!still.matches;go()})
to=2*Math.floor(room()/2);go()
})()
