import fragment from './glass.frag?raw'

const vertex = `#version 300 es
out vec2 uv;
void main(){
  uv=vec2(float((gl_VertexID<<1)&2),float(gl_VertexID&2));
  gl_Position=vec4(uv*2.-1.,0.,1.);
}`

export function glass(canvas: HTMLCanvasElement) {
  const gl = canvas.getContext('webgl2', { alpha: true, depth: false, antialias: false })
  if (!gl) return null
  const program = gl.createProgram()
  if (!program) return null
  for (const [type, source] of [[gl.VERTEX_SHADER, vertex],[gl.FRAGMENT_SHADER, fragment]] as const) {
    const shader = gl.createShader(type)
    if (!shader) continue
    gl.shaderSource(shader, source)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
    gl.deleteShader(shader)
  }
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    gl.deleteProgram(program)
    return null
  }
  gl.useProgram(program)
  const angle = gl.getUniformLocation(program, 'angle')
  const zoom = gl.getUniformLocation(program, 'zoom')
  const texture = gl.createTexture()
  gl.bindTexture(gl.TEXTURE_2D, texture)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
  gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, true)
  const mask = document.createElement('canvas')
  const ctx = mask.getContext('2d')!
  return {
    imprint(title: HTMLElement, dark: boolean, opening: boolean) {
      const rect = canvas.getBoundingClientRect()
      const size = Math.min(1300, Math.round(rect.width * Math.min(2, devicePixelRatio * 1.25)))
      if (!size) return
      if (canvas.width !== size || canvas.height !== size) {
        canvas.width = canvas.height = size
      }
      mask.width = mask.height = size
      gl.viewport(0, 0, size, size)
      ctx.scale(size / rect.width, size / rect.width)
      ctx.textAlign = 'center'
      ctx.textBaseline = 'middle'
      ctx.fillStyle = 'white'
      if (!opening) for (const line of title.querySelectorAll('span')) {
        const box = line.getBoundingClientRect()
        const style = getComputedStyle(line)
        ctx.font = style.fontWeight + ' ' + style.fontSize + ' ' + style.fontFamily
        ctx.letterSpacing = style.letterSpacing
        ctx.fillText(line.textContent || '', box.left - rect.left + box.width / 2, box.top - rect.top + box.height / 2)
      }
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, mask)
      gl.uniform3fv(gl.getUniformLocation(program,'paper'), dark ? [.115,.114,.11] : [.898,.89,.867])
      gl.uniform3fv(gl.getUniformLocation(program,'ink'), dark ? [.97,.97,.95] : [.04,.04,.04])
    },
    draw(time: number, travel: number) {
      gl.uniform2f(angle, .23 * Math.sin(time * .83) + travel * 1.27, .12 * Math.cos(time * .74) + .2 * travel)
      gl.uniform1f(zoom, 1 + 6 * travel ** 3)
      gl.clear(gl.COLOR_BUFFER_BIT)
      gl.drawArrays(gl.TRIANGLES, 0, 3)
    },
    dispose() {
      gl.deleteTexture(texture)
      gl.deleteProgram(program)
    }
  }
}
