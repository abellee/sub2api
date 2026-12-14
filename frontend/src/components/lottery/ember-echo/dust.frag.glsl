varying vec3 tint;
varying vec2 offset;
void main(){
  float r=dot(offset,offset);
  gl_FragColor=vec4(tint,exp(-r*13.)+.07*exp(-r*4.));
}
