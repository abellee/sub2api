varying vec2 vUv;
uniform sampler2D tDiffuse;
void main(){
 vec3 c=texture2D(tDiffuse,vUv).rgb;
 float l=dot(c,vec3(.2126,.7152,.0722));
 c=mix(vec3(l),c,1.14);
 c*=mix(vec3(.86,.87,1.06),vec3(1.06,.995,.91),smoothstep(.04,.65,l));
 vec2 uv=(vUv-.5)*vec2(1.,.88);
 c*=1.-smoothstep(.045,.51,dot(uv,uv))*.54;
 float grain=fract(52.982*fract(dot(gl_FragCoord.xy,vec2(.06711,.005837))))-.5;
 gl_FragColor=vec4(max(vec3(0.),c+grain*min(.004,.064*l)),1.);
}
