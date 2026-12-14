#include <packing>
varying vec2 vUv;
uniform highp sampler3D volume;
uniform sampler2D tDepth,shadowTex;
uniform mat4 unproject,toWorld,shadowView;
uniform float time,uCharge,uOpen,uBeam,uBeamWidth,uFlash,uRelease;
uniform int steps;
uniform mat4 chestSpace;
uniform vec3 anchor;
// Integrate only the luminous interior, stopping at the nearest opaque surface.
vec3 innerLight(vec3 eye,vec3 ray,float stopAt){
 vec3 o=(chestSpace*vec4(eye,1.)).xyz;
 vec3 d=mat3(chestSpace)*ray;
 vec3 a=(vec3(-2.,1.55,-1.)-o)/d,b=(vec3(2.,5.9,1.16)-o)/d;
 vec3 lo=min(a,b),hi=max(a,b);
 float enter=max(0.,max(lo.x,max(lo.y,lo.z)));
 float leave=min(stopAt,min(hi.x,min(hi.y,hi.z)));
 if(leave<=enter)return vec3(0.);
 float dt=(leave-enter)/22.,sum=0.;
 for(int i=0;i<22;i++){
  vec3 p=o+d*(enter+dt*(float(i)+.5));
  float h=p.y-1.55;
  vec3 wind=p*vec3(.4,.125,.42)-vec3(.01,.135,.018)*time;
  float f=textureLod(volume,wind,0.).r;
  float fine=textureLod(volume,wind*2.86+f*.18,0.).r;
  float r=length(p.xz-vec2(.0,.24)+.26*(vec2(f,fine)-.5));
  float plume=exp(-r*(1.2+.35*h))*exp(-h*.48)*smoothstep(.28,.72,f*.66+fine*.45);
  float filaments=smoothstep(.48,.71,textureLod(volume,vec3(p.xz*.72,time*.03),0.).r);
  float edge=1.-smoothstep(1.48,2.,abs(p.x));
  float base=exp(-abs(p.y-1.84)*7.)*(.12+f*f*1.78)*edge*(1.-.67*uOpen);
  sum+=dt*(base*uCharge+plume*(uOpen+uFlash*.83)*(.13+filaments*1.4))*(1.-smoothstep(3.,4.32,h));
 }
 return vec3(2.1,.68,.085)*sum;
}
float visibility(vec3 p){
 vec4 s=shadowView*vec4(p,1.);
 vec3 coord=s.xyz/s.w;
 if(any(lessThan(coord,vec3(0.)))||any(greaterThan(coord,vec3(1.))))return 1.;
 return smoothstep(-.001,.0007,unpackRGBAToDepth(textureLod(shadowTex,coord.xy,0.))-coord.z+.0002);
}
void main(){
 float depth=texture2D(tDepth,vUv).x;
 vec4 v=unproject*vec4(vUv*2.-1.,depth*2.-1.,1.);
 vec3 eye=toWorld[3].xyz,ray=mat3(toWorld)*normalize(v.xyz);
 float farT=min(length(v.xyz/v.w),150.);
 // Center the integration interval on the skew light axis. Quadratic spacing
 // resolves the hot filament without a random screen-space dither.
 vec2 slope=vec2(1.,-4.)/34.;

 vec2 origin=eye.xz-anchor.xz-slope*(eye.y-anchor.y);
 vec2 dir=ray.xz-slope*ray.y;
 float mid=-dot(dir,origin)/dot(dir,dir);
 float energy=0.;vec3 scatter=vec3(0.);
 // Normalize integrated density as the column widens to retain detail in the core.
 float haloWidth=sqrt(uBeamWidth);
 if(length(origin+dir*mid)<8. && mid<farT+8.){
  for(int i=0;i<steps;i++){
   float u=(float(i)+.5)*2./float(steps)-1.;
   float t=mid+u*abs(u)*8.;
   if(t>farT)break;
   if(t<0.)continue;
   vec3 p=eye+ray*t;
   if(p.y<1.)continue;
   vec3 wind=p*vec3(.126,.095,.126)+vec3(time*.006,time*.033,0.);
   float n=textureLod(volume,wind,0.).r, grain=textureLod(volume,wind*2.12,0.).r;
   float h=p.y-anchor.y;
   vec2 axis=origin+dir*t;
   vec2 d=axis+vec2(n-.5,grain-.5)*.13;
   float r=length(d),spread=1.+max(0.,16.-p.y)*.048;
   float pulse=pow(.5+.5*cos(1.12*h+time*1.32+1.2*n),3.);
   float core=r/uBeamWidth;
   float column=exp(-core*core*68.)*(6.45+1.35*pulse)/uBeamWidth;
   column+=exp(-r*4.8/haloWidth)*.83/haloWidth;
   spread*=mix(1.,haloWidth,.54);
   float fan=exp(-r*1.56/spread)*.17/spread;
   float shafts=textureLod(volume,vec3(axis/spread*.48,time*.009),0.).r;
   fan*=.1+3.6*smoothstep(.42,.8,shafts);
   // Separate off-axis strands open out above the reliquary.
   vec2 left=d+vec2(.35+.083*h,-.043*h),right=d-vec2(.28+.048*h,.032*h);
   float threads=exp(-dot(left,left)*22.)*.68+exp(-dot(right,right)*53.)*.8;
   float density=(column+fan+threads*(.18+1.18*shafts))*(.46+n*.84+grain*.19);
   density*=exp(-.006*t);
   float light=visibility(p)*smoothstep(anchor.y-2.4,anchor.y,p.y);
   energy+=density*light*abs(u)*32./float(steps);
  }
 }

 float t=clamp(dot(anchor-eye,ray),0.,farT);
 float dist=length(eye+ray*t-anchor);
 scatter=vec3(1.,.42,.075)*(energy+1.55*exp(-dist*4.1)+6.*exp(-dist*12.));
 scatter+=vec3(1.,.74,.22)*max(0.,energy-1.)*.76;
 scatter*=uBeam;
 vec3 offset=eye+ray*t-anchor;
 float ripple=fract(time*.68);
 float crest=exp(-abs(length(offset)-ripple*.96)*28.);
 scatter+=vec3(1.,.42,.08)*crest*sin(ripple*3.14159)*.58*uCharge*(1.-uOpen);
 gl_FragColor=vec4(scatter+innerLight(eye,ray,farT),farT);
}
