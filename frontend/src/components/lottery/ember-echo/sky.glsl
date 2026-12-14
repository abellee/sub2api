varying vec2 vUv;
uniform highp sampler3D volume;
uniform sampler2D nebula;
uniform mat4 unproject,toWorld;
uniform float time;
float noise3(vec3 p){return texture(volume,p).r;}
float fbm(vec3 p){
  return .49*noise3(p)+.26*noise3(p.yzx*2.13+.18)+.14*noise3(p.zxy*4.41)
         +.073*noise3(p*9.16+.62)+.037*noise3(p.yzx*18.7);
}
// Two independent eddies advect the fine structure, not the whole sky.
vec2 eddies(vec3 p,float t){
  return vec2(noise3(p+vec3(0.,t,-t*.37)),noise3(p.zxy+vec3(t*.64,.47,-t)))-.5;
}
mat2 turn(float a){return mat2(cos(a),sin(a),-sin(a),cos(a));}
vec3 galacticDisk(vec2 p,float timeSec){
  vec2 g=turn(-.418)*(p-vec2(.098,.148));
  g.y*=3.05;
  float r=length(g);
  float rotation=timeSec*(.009+.044*exp(-r*10.));
  vec2 orbit=turn(rotation)*g;
  vec3 q=vec3(orbit*2.6,.35+timeSec*.0027);
  vec2 warp=eddies(q*.72,timeSec*.005);
  float clouds=fbm(q+vec3(warp*.25,0.));
  float angle=atan(orbit.y,orbit.x)+log(.019+r)*3.7+warp.x*1.97;
  float arm=pow(.5+.5*sin(2.*angle),4.);
  float knots=fbm(vec3(turn(-rotation*1.57)*orbit*7.,.18-timeSec*.004)+clouds*.39);
  float lane=smoothstep(.33,.59,clouds+knots*.18-.075);
  float glow=exp(-r*9.8)*lane*(.31+knots*1.47);
  vec3 light=mix(vec3(.157,.125,.57),vec3(.91,.284,.56),arm);
  light+=vec3(.46,.46,1.)*smoothstep(.46,.72,knots)*(.38+arm);
  return light*glow+vec3(2.23,1.14,1.25)*exp(-r*43.)+vec3(.105,.05,.23)*exp(-r*7.);
}
void main(){
  vec3 ray=mat3(toWorld)*(unproject*vec4(vUv*2.-1.,1.,1.)).xyz;
  vec2 slope=ray.xy/max(.06,-ray.z);
  // Intersect the view ray with stratified volumes relative to the hero camera.
  vec3 eye=toWorld[3].xyz-vec3(0.,5.1,33.);
  vec2 parallax=eye.xy+slope*eye.z;
  vec2 farP=slope+parallax/780.;
  vec3 farQ=vec3(farP*1.41,.146+time*.00082);
  float deep=fbm(farQ+vec3(eddies(farQ,time*.001)*.22,0.));
  vec3 sky=vec3(.0012,.0016,.007)+vec3(.012,.006,.052)*smoothstep(.32,.73,deep);
  sky+=galacticDisk(slope+parallax/370.,time);
  float transmission=1.;
  // Far to near, extinction between layers carves pockets into the emissive gas.
  for(int i=0;i<3;i++){
    float k=float(i);
    vec2 p=slope+parallax/(248.-k*58.);
    vec3 q=vec3(p*vec2(1.48,1.86),.62+k*.19);
    float flow=(.0036+.0013*k)*time;
    vec2 warp=eddies(q*.68,flow);
    q.xy+=.2*warp;
    q.z+=flow*(k-1.26);
    float n=fbm(q);
    float f=fbm(q*2.52+vec3(warp.yx*.17,n*.55));
    vec2 uv=vec2(.5,.43)+p*vec2(.59,.86)+vec2(.02*k,.054*sin(p.x*6.))+warp*.043;
    float gas=dot(texture2D(nebula,uv,1.6).rgb,vec3(.38,.5,.12));
    float spine=p.y+.266+.09*sin(p.x*5.+.4)+(n-.5)*.5;
    float band=exp(-abs(spine)*8.3)+.52*exp(-abs(p.y-.42*p.x-.108+(n-.5)*.45)*12.);
    float density=smoothstep(.394,.74,.53*n+.51*f+.124*gas);
    float fissures=fbm(q*4.7+vec3(n,f,warp.x)*.52);
    float soot=smoothstep(.43,.69,fissures)*smoothstep(.43,.62,1.-n);
    float rim=exp(-abs(f-.54+.16*(n-.5))*32.);
    float pulse=.87+.13*sin(q.x*12.+q.y*6.+time*.48+k*3.1+n*9.);
    vec3 color=mix(vec3(.035,.05,.275),vec3(.238,.06,.346),smoothstep(.39,.66,n));
    color+=vec3(.074,.146,.31)*rim*gas*2.4;
    float absorb=min(.82,band*((1.-density)*.31+soot*.52));
    sky=sky*(1.-absorb)+color*band*density*density*(.37+gas*1.65)*pulse*(1.-soot*.7);
    transmission*=1.-absorb;
  }
  vec2 nearP=slope+parallax/88.;
  vec3 nearQ=vec3(nearP*1.79,.23-time*.007);
  float veil=fbm(nearQ+vec3(eddies(nearQ*.74,-time*.008)*.28,0.));
  float mist=smoothstep(.46,.69,veil)*exp(-abs(nearP.y+.071+.11*sin(nearP.x*7.)+.38*(veil-.5))*9.);
  sky+=vec3(.098,.042,.23)*mist+vec3(.021,.015,.064)*exp(-length(nearP-vec2(0.,-.04))*4.);
  gl_FragColor=vec4(sky*(1.-.42*smoothstep(.26,.73,length(slope))),transmission*(1.-mist*.48));
}
