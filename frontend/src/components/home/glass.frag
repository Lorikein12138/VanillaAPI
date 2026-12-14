#version 300 es
precision highp float;
uniform sampler2D typeMask;
uniform vec2 angle;
uniform vec3 paper;
uniform vec3 ink;
uniform float zoom;
in vec2 uv;
out vec4 color;

float bar(vec2 p, vec2 a, vec2 b) {
  vec2 v=b-a;
  return length(p-a-v*clamp(dot(p-a,v)/dot(v,v),0.,1.));
}
float mark(vec3 p) {
  // Continuous VA ligature, with a shared diagonal and a short crossbar.
  float edge=min(bar(p.xy,vec2(-.91,.51),vec2(-.42,-.51)),
                 bar(p.xy,vec2(-.42,-.51),vec2(.16,.51)));
  edge=min(edge,bar(p.xy,vec2(.16,.51),vec2(.72,-.51)));
  edge=min(edge,bar(p.xy,vec2(-.224,-.17),vec2(.51,-.17)));
  vec2 q=vec2(edge-.04,abs(p.z)-.054);
  return length(max(q,0.))+min(max(q.x,q.y),0.)-.046;
}
vec3 normalAt(vec3 p){
  vec2 e=vec2(.001,0.);
  return normalize(vec3(mark(p+e.xyy)-mark(p-e.xyy),
    mark(p+e.yxy)-mark(p-e.yxy), mark(p+e.yyx)-mark(p-e.yyx)));
}
float panel(float x,float a,float b){
  return smoothstep(a-.018,a,x)*(1.-smoothstep(b,b+.018,x));
}
void main(){
  float x=angle.x, y=angle.y;
  mat3 rotation=mat3(cos(x),0.,sin(x), 0.,1.,0., -sin(x),0.,cos(x))
    *mat3(1.,0.,0.,0.,cos(y),-sin(y),0.,sin(y),cos(y));
  vec2 screen=(uv-.5)*2.36/zoom;
  vec3 dir=rotation*vec3(0.,0.,-1.);
  vec3 p=rotation*vec3(screen,1.45)+vec3(-.095,0.,0.);
  float d=1.;
  for(int i=0;i<42;i++){
    d=mark(p);
    if(d<.00045||p.z < -1.6) break;
    p+=dir*d;
  }
  if(d>.001) discard;
  vec3 n=transpose(rotation)*normalAt(p);
  vec3 r=reflect(vec3(0.,0.,-1.),n);
  // Studio softboxes and a narrow prism along the polished edges.
  float a=dot(r,normalize(vec3(.71,.82,.43)))+.13*sin(p.y*9.+p.x*5.);
  float b=dot(r,normalize(vec3(-.4,.76,-.56)));
  float shine=panel(a,.53,.62)+panel(b,.1,.19)+panel(a,-.89,-.82)+panel(b,-.49,-.435);
  float shade=panel(a,-.44,-.28)+panel(b,.43,.53);
  vec2 bend=(n.xy*.012+angle*.006)*min(zoom,1.6);
  vec3 glyph=vec3(texture(typeMask,uv+bend*1.06).r, texture(typeMask,uv+bend).r,
                  texture(typeMask,uv+bend*.94).r);
  vec3 base=mix(paper,ink,glyph*.19);
  float rim=1.-abs(n.z);
  vec3 spectrum=.5+.5*cos(vec3(0.,2.1,4.2)+a*11.+p.y*12.+b*7.);
  base=mix(base,vec3(.89,.93,.98),.13+.18*rim);
  base*=1.-min(.48,shade*.32+rim*.15);
  base=mix(base,spectrum,.045+.23*rim+.06*shade);
  base=mix(base,vec3(1.),clamp(.76*shine+pow(rim,4.),0.,1.));
  float alpha=.28+.68*smoothstep(.03,.58,rim)+.14*shine;
  alpha=clamp(alpha,0.,.96);
  color=vec4(base*alpha,alpha);
}
