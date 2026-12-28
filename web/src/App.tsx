import { BrowserRouter, Route, Routes } from 'react-router-dom'
import AccountPage from './pages/AccountPage'
import FavoritesPage from './pages/FavoritesPage'
import GalleryLayout from './pages/GalleryLayout'
import GalleryPage from './pages/GalleryPage'
import GallerySettingsPage from './pages/GallerySettingsPage'
import Home from './pages/Home'

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/galleries" element={<Home />} />
        <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route index element={<GalleryPage />} />
          <Route path="favorites" element={<FavoritesPage />} />
          <Route path="settings" element={<GallerySettingsPage />} />
        </Route>
        <Route path="/account" element={<AccountPage />} />
      </Routes>
    </BrowserRouter>
  )
}
