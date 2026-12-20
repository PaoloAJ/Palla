import './gallery.css'
import { mountControls } from './controls'
import { initFavorites } from './favorites'
import { createViewer } from './viewer'

function start() {
  mountControls()
  const grid = document.getElementById('photos')
  if (grid) createViewer(grid)
  initFavorites(document)
}

if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start)
else start()
