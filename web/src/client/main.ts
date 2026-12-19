import './gallery.css'
import { mountControls } from './controls'
import { createViewer } from './viewer'

function start() {
  mountControls()
  const grid = document.getElementById('photos')
  if (grid) createViewer(grid)
}

if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start)
else start()
