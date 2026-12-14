uniform mat4 chestSpace;
uniform float uClock,uCharge,uOpen,uFlash,uWave;
vec3 posAt(vec2 uv){
 vec4 v=unproject*vec4(uv*2.-1.,texture2D(tDepth,uv).x*2.-1.,1.);
 return v.xyz/v.w;
}
float occlusion(vec3 p,vec3 n){
 float sum=0.,a=hash(floor(gl_FragCoord.xy))*.9;
 for(int i=0;i<16;i++){
  float r=(float(i)+.5)/16.;a+=2.39996;
  vec3 d=posAt(vUv+vec2(cos(a),sin(a))*vec2(.62,1.)*(.034+r*r*.72)/(-p.z))-p;
  float d2=dot(d,d);
  sum+=max(0.,dot(d,n)*inversesqrt(.00001+d2)-.12)*(1.-smoothstep(.04,.84,d2));
 }
 return max(.37,1.-sum*.145);
}
vec3 reflection(vec3 p,vec3 n){
 vec3 ray=reflect(normalize(p),n);
 float t=.085;
 for(int i=0;i<36;i++){
  vec3 samplePos=p+n*.042+ray*t;
  vec4 clip=projectView*vec4(samplePos,1.);
  vec2 uv=clip.xy/clip.w*.5+.5;
  if(any(greaterThan(abs(uv-.5),vec2(.5))))break;
  float delta=posAt(uv).z-samplePos.z;
  if(delta>0. && delta<.12+t*.085){
   float fade=1.-smoothstep(.34,.5,max(abs(uv.x-.5),abs(uv.y-.5)));
   return min(vec3(2.4),texture2D(beauty,uv).rgb)*fade*exp(-.086*t);
  }
  t+=.064+t*.086;
 }
 return vec3(0.);
}
void main(){
 vec3 p=posAt(vUv),ray=mat3(toWorld)*normalize(p),eye=toWorld[3].xyz;
 float dist=length(p);vec3 world=eye+ray*dist;
 vec3 normal=normalize(cross(dFdx(p),dFdy(p)));
 vec3 color=texture2D(beauty,vUv).rgb;
 if(dist>=154.)color+=heavens(ray);
 else{
  if(dist<53.)color*=occlusion(p,normal);
  if(abs(world.y)<.14 && abs(world.x)<9.4 && world.z<6. && (mat3(toWorld)*normal).y>.82){
   vec2 ripple=vec2(field(world*.52),field(world*.47+.38))-.5;
   color+=reflection(p,normalize(normal+vec3(ripple.x,0.,ripple.y)*.093))*.29;
  }
  float fog=1.-exp(-max(dist-22.,0.)*.013*exp(-.047*world.y));
  vec3 mist=mix(vec3(.016,.019,.061),vec3(.052,.039,.165),exp(-abs(world.y)*.19));
  float density=.57+field(world*.032+vec3(time*.001,0.,0.))*.65;
  color=mix(color,mist,fog*density*.81);
 }
 vec4 light=texture2D(shafts,vUv);
 color+=light.rgb*(1.-smoothstep(1.,4.,light.a-dist));
 // Project the expanding wave in chest space, clipped by the frontmost scene depth.
 vec3 o=(chestSpace*vec4(eye,1.)).xyz-vec3(0.,2.32,.27);
 vec3 d=mat3(chestSpace)*ray;
 float hit=clamp(-dot(o,d)/dot(d,d),0.,dist);
 vec3 q=o+d*hit;
 float r=length(q);
 if(r<13.){
  // Ease the wave to a stop and fade both the glow and refraction before the cutoff.
  float radius=11.2*uWave*(1.85-.85*uWave);
  float fade=smoothstep(0.,.095,uWave)*(1.-smoothstep(.42,1.,uWave));
  float edge=abs(r-radius);
  float front=(.76*exp(-edge*5.)+.24*exp(-edge*1.8))*fade;
  float shimmer=(field(q*.45+vec3(0.,uClock*.09,0.))-.5)*uCharge*(1.-uOpen)*exp(-r*.95);
  vec2 uv=vUv+normalize(q.xy+.0001)*(.004*shimmer+.003*front);
  if(dist<154. && abs(length(posAt(uv))-dist)<.25)
    color+=texture2D(beauty,uv).rgb-texture2D(beauty,vUv).rgb;
  color+=vec3(1.,.48,.1)*(front*.54+uFlash*.93*exp(-r*1.16));
 }
 gl_FragColor=vec4(max(color,vec3(0.)),1.);
}
