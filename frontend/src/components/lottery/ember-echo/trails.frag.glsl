varying vec3 tint;
centroid varying vec2 path;
void main(){
  // With MSAA a thin triangle may cover only a corner of the pixel. Keep the
  // head falloff bounded even when interpolation extrapolates past its tip.
  float along=clamp(path.x,0.,1.);
  float tail=1.-along;
  float intensity=(.47*tail*tail+1.52*exp(-along*28.))*exp(-path.y*path.y*3.4);
  float edge=1.-smoothstep(.72,1.,abs(path.y));
  gl_FragColor=vec4(tint*intensity,edge);
}
