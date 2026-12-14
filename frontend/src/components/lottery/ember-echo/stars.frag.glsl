varying vec3 tint;
varying float radius,halo;
void main(){
  vec2 q=gl_PointCoord-.5;
  float r=length(q);
  float mask=1.-smoothstep(.34,.5,r);
  float light=exp(-r*r*58.)+halo*.24*exp(-r*12.);
  gl_FragColor=vec4(tint*light*mask,mask);
}
