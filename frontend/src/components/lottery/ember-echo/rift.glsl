varying vec2 vUv;
uniform highp sampler3D volume;
uniform sampler2D skyMap,starMap,tDepth,beauty,shafts;
uniform mat4 unproject,toWorld,projectView;
uniform float time;
float hash(vec2 p){vec3 a=fract(p.xyx*vec3(.1031,.103,.0973));a+=dot(a,a.yzx+33.33);return fract((a.x+a.y)*a.z);}
float field(vec3 p){return textureLod(volume,p,0.).r;}

// A fault in front of the galaxy. Bend only the rays reaching the sky buffers.
vec3 heavens(vec3 ray){
  vec3 eye=toWorld[3].xyz-vec3(0.,5.1,33.);
  vec2 p=(eye.xy+ray.xy*((183.+eye.z)/max(.05,-ray.z)))/183.;
  vec2 q=mat2(.795,-.607,.607,.795)*(p-vec2(-.183,.139));
  vec3 emission=vec3(0.);
  float occult=0.;
  vec2 bend=vec2(0.);
  if(abs(q.x)<.148 && abs(q.y)<.09){
    float x=q.x, t=time*.017;
    float a=field(vec3(x*3.96,.387,t))-.5;
    float b=field(vec3(x*11.6,t*.63,.305))-.5;
    float fine=field(vec3(x*39.3,.41,-t*.5))-.5;
    float axis=.011*sin(34.*x+sin(t*5.)*.44)+a*.032+b*.012+fine*.006;
    float y=q.y-axis;
    float taper=1.-smoothstep(.018,.128,abs(x));
    float opening=max(.0001,.006+.0034*sin(47.*x+time*.51)+a*.009+b*.004)*taper;
    float edge=field(vec3(x*24.6,sign(y)*.14,t))-.5;
    float d=abs(y)-opening*(1.+edge*.94);
    float width=max(.00032,1.42/(projectView[1][1]*float(textureSize(starMap,0).y)));
    float pulse=.74+.26*sin(time*.84+72.*x+b*3.);
    float halo=exp(-abs(d)*152.);
    float filament=exp(-abs(d)/width);
    float fork=abs(y-.038*(x*9.+.34)-a*.018);
    filament*=.64+smoothstep(.34,.63,.5+edge)*.54;
    filament+=.42*exp(-fork/width)*(1.-smoothstep(.01,.064,abs(x+.012)));
    float spur=abs(y+.43*(x-.024)+.013*b+.007*fine);
    filament+=.37*exp(-spur/width)*(1.-smoothstep(.002,.038,abs(x-.04)));
    emission=taper*pulse*(vec3(.36,.14,.85)*filament+vec3(.094,.019,.32)*halo);
    occult=sqrt(taper)*(1.-smoothstep(-width,width,d))*.98;
    float lens=taper*exp(-abs(y)*75.)*(1.-smoothstep(.045,.078,abs(y)));
    vec2 deflect=vec2(.003*sin(time*.38+38.*x),.009*y/(.003+abs(y)))*lens;
    vec3 local=vec3(mat2(.795,.607,-.607,.795)*deflect,0.);
    vec4 proj=projectView*vec4(transpose(mat3(toWorld))*(ray+local),0.);
    bend=proj.xy/proj.w*.5+.5-vUv;
  }
  vec2 uv=clamp(vUv+bend,.0001,.9999);
  vec4 cloud=texture2D(skyMap,uv);
  return (cloud.rgb+texture2D(starMap,uv).rgb*cloud.a)*(1.-occult)+emission;
}
