import './landing.css'
import { mountThemeControl } from '../client/controls'

// The page's photos are named in the server's template. Importing them here is
// what puts them in the build and its manifest.
import.meta.glob('./photos/*', { eager: true, query: '?url', import: 'default' })

const theme = document.getElementById('theme')
if (theme) mountThemeControl(theme)
