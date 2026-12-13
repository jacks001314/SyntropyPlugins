import { mount as mountTeacherBoard } from './app.js'

export function mount(context) {
  const stylesheet = document.createElement('link')
  stylesheet.rel = 'stylesheet'
  stylesheet.href = context.assetUrl('styles.css')
  context.root.appendChild(stylesheet)
  return mountTeacherBoard(context)
}
