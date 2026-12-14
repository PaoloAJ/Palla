import { BrowserRouter, Route, Routes } from 'react-router-dom'
import DevUpload from './pages/DevUpload'
import Home from './pages/Home'

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/" element={<Home />} />
        <Route path="/dev/upload" element={<DevUpload />} />
      </Routes>
    </BrowserRouter>
  )
}
