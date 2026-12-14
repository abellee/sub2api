uniform float uClock,uCharge,uOpen,uRelease,uContact,uBeam,uBeamWidth,uUnlock;
uniform vec2 resolution;
varying vec3 tint;
centroid varying vec2 path;
float rand(float x){return fract(sin(x*13.138+3.49)*4375.123);}
// Every trail samples its own earlier positions. Its tail follows the same curve as its head.
vec3 pointAt(float a,vec4 seed,float kind){
  float angle=seed.x*6.283185;
  float swing=seed.z>.5?1.:-1.;
  float rad=seed.y;
  if(kind<.46){
    float approach=a*a*(.66+.34*a);
    float radius=(1.-approach)*(3.2+rad*6.9);
    float theta=angle+swing*(.32*a+approach*(1.25+seed.w*2.6)*uCharge);
    float h=sin(theta)*.58+.32;
    vec3 p=vec3(cos(theta)*radius,1.119+radius*h,1.84+radius*(seed.z-.35)*1.19);
    p.y=max(.18,p.y);
    // Reach the front seal from in front of the armor.
    p.z=mix(p.z,1.84+radius*.39,smoothstep(.54,.88,approach));
    return p;
  }
  if(kind<.65){
    float h=(1.-a)*16.;
    float r=(.08+.49*rad)*sqrt(uBeamWidth)*smoothstep(0.,1.4,h);
    float theta=angle+h*swing*.28;
    return vec3(r*cos(theta)+h*.016,uContact+h,r*sin(theta)-h*.12);
  }
  if(kind<.84){
    float r=(.21+1.65*rad)*(1.-.65*sin(a*3.14));
    float theta=angle+a*3.35*swing;
    return vec3(r*cos(theta),1.59+a*(2.3+seed.w*3.),.2+.5*r*sin(theta));
  }
  if(kind<.91){
    float t=angle+a*3.5;
    return vec3(cos(t)*1.85,1.8+sin(a*3.14)*.63,1.19+a*seed.y);
  }
  float r=(2.*a-a*a)*(2.8+4.1*seed.z);
  return vec3(cos(angle)*r,2.72+r*(rad-.37)+a*(1.-a)*2.,.3+sin(angle)*r);
}
void main(){
  float id=float(gl_InstanceID)+1.;
  vec4 seed=vec4(rand(id),rand(id+953.),rand(id+1853.),rand(id+2381.));
  float kind=rand(id+3941.);
  float age=fract(seed.w+uClock*(.19+seed.y*.18));
  float power=0.,tail=.04;
  bool falling=kind>=.46 && kind<.65;
  if(kind<.46){
    power=smoothstep(kind,kind+.072,uCharge*.53)*(1.-smoothstep(.02,.49,uOpen));
    tail=(.017+.066*seed.w)*(.12+.88*uCharge);
  }else if(kind<.65){
    age=fract(seed.w+uClock*(.115+.085*seed.y));
    power=uBeam*(.24+.17*seed.z);
    tail=.011+seed.z*.013;
  }else if(kind<.84){
    power=smoothstep(.15,.8,uOpen);
    tail=.018+.047*seed.y;
  }else if(kind<.91){
    power=uUnlock*(1.-uOpen);
  }else{
    age=clamp((uRelease-seed.w*.21)/(.91+seed.x*1.39),0.,1.);
    power=1.6;
    tail=.088;
  }
  power*=smoothstep(0.,.12,age)*(1.-smoothstep(kind<.46?.976:.83,1.,age));
  if(power<.001){gl_Position=vec4(2.,2.,2.,1.);return;}
  float u=position.x;
  float a=max(.0,age-u*tail);
  vec4 mv=modelViewMatrix*vec4(pointAt(a,seed,kind),1.);
  vec4 clip=projectionMatrix*mv;
  vec4 next=projectionMatrix*modelViewMatrix*vec4(pointAt(a+.001,seed,kind),1.);
  vec2 tangent=normalize((next.xy*clip.w-clip.xy*next.w)*resolution+vec2(.00001));
  float head=exp(-u*38.);
  float size=clamp((.009+seed.x*.014)*projectionMatrix[1][1]*resolution.y/max(1.,-mv.z),.95,4.);
  // A soft, resolved footprint keeps subpixel sparks from flashing on and off.
  if(falling) size=clamp(size,1.58,2.25);
  vec2 offset=vec2(-tangent.y,tangent.x)*position.y*(.54+head*.68)*(1.-u*.52);
  offset*=smoothstep(-.004,.009,u);
  clip.xy+=(offset+tangent*head*.78)*size*2./resolution*clip.w;
  gl_Position=clip;
  path=vec2(falling ? u*.72 : u,position.y);
  tint=mix(vec3(2.8,.86,.13),vec3(3.6,2.26,.54),seed.z);
  tint.g=min(tint.g,tint.r*.32);
  tint.b=min(tint.b,tint.r*.12);
  tint*=power;
}
