import './gallery.css'
import { mountControls } from './controls'

if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', () => mountControls())
else mountControls()
