import { BrowserRouter, Route, Routes } from 'react-router-dom'
import AccountPage from './pages/AccountPage'
import FavoritesPage from './pages/FavoritesPage'
import GalleryPage from './pages/GalleryPage'
import GallerySettingsPage from './pages/GallerySettingsPage'
import Home from './pages/Home'

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/galleries" element={<Home />} />
        <Route path="/galleries/:id" element={<GalleryPage />} />
        <Route path="/galleries/:id/settings" element={<GallerySettingsPage />} />
        <Route path="/galleries/:id/favorites" element={<FavoritesPage />} />
        <Route path="/account" element={<AccountPage />} />
      </Routes>
    </BrowserRouter>
  )
}
