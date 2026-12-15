import { BrowserRouter, Routes, Route, Outlet } from 'react-router-dom'
import HomeRedirect from './pages/home/HomeRedirect'
import OverviewPage from './pages/home/OverviewPage'
import TypeHomePage from './pages/home/TypeHomePage'
import { homePages } from './utils/homePages'
import DownloadsPage from './pages/downloads/DownloadsPage'
import Layout from './components/layout/Layout'
import ScrollToTop from './components/layout/ScrollToTop'
import LoginPage from './pages/login/LoginPage'
import ProtectedRoute from './components/layout/ProtectedRoute'
import SettingsPage from './pages/settings/SettingsPage'
import Discover from './pages/discover/Discover'
import {
  AlbumDetailsPage, CollectionPage,
  AnimeDetailsPage, LightNovelDetailsPage,
  MangaDetailsPage, MovieDetailsPage
} from './pages/details'
import { LightNovelReader, MangaReader, PlayerPage } from './pages/viewer'
import UserManagementPage from './pages/management/UserManagementPage'
import InsightsPage from './pages/insights/InsightsPage'
import AccountPage from './pages/account/AccountPage'
import NotificationsPage from './pages/notifications/NotificationsPage'
import AudioPlayer from './pages/viewer/AudioPlayer'
import Toaster from './components/Toaster'
import RatingPrompt from './components/RatingPrompt'
import NotFound from './components/states/NotFound'
import ErrorBoundary, { PageBoundary } from './components/states/ErrorBoundary'
import useAppUpdate from './hooks/useAppUpdate'

// reloads a tab left on an older build; needs the router for page changes
function AppUpdater() {
  useAppUpdate()
  return null
}

function App() {
  return (
    <BrowserRouter>
      <ScrollToTop/>
      <AppUpdater/>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route element={<ProtectedRoute><PageBoundary><Outlet/></PageBoundary></ProtectedRoute>}>
          {/* viewers fill the screen, without the sidebar or tab bar */}
          <Route path='/watch/:type/:id' element={<PlayerPage/>} />
          <Route path="/light-novels/:id/volumes/:volumeId/read" element={<LightNovelReader/>} />
          <Route path='/manga/:id/chapters/:chapterId/read' element={<MangaReader/>} />
        </Route>
        <Route element={<ProtectedRoute><Layout><PageBoundary><Outlet /></PageBoundary></Layout></ProtectedRoute>}>
          {/* "/" opens the home page the user picked */}
          <Route path="/" element={<HomeRedirect/>} />
          <Route path="/home" element={<OverviewPage/>} />
          {homePages.filter(page => page.type).map(page => (
            // keyed so switching types starts the page fresh, search and all
            <Route key={page.key} path={page.path} element={<TypeHomePage key={page.key} pageKey={page.key}/>} />
          ))}
          <Route path="/downloads" element={<DownloadsPage />} />
          <Route path='/users' element={<UserManagementPage/>} />
          <Route path='/insights' element={<InsightsPage/>} />
          <Route path='/notifications' element={<NotificationsPage/>} />
          <Route path="/discover" element={<Discover />} />
          <Route path="/settings" element={<SettingsPage/>} />
          <Route path="/account" element={<AccountPage/>} />
          <Route path="/anime/:id" element={<AnimeDetailsPage/>} />
          {/* regular shows are series like anime, on the same page without the anime-only parts */}
          <Route path="/tv/:id" element={<AnimeDetailsPage/>} />
          <Route path='/albums/:id' element={<AlbumDetailsPage/>}/>
          <Route path='/playlists/:id' element={<CollectionPage/>}/>
          <Route path='/collections/:id' element={<CollectionPage/>}/>
          <Route path="/light-novels/:id" element={<LightNovelDetailsPage />} />
          <Route path="/manga/:id" element={<MangaDetailsPage/>}/>
          <Route path='/movies/:id' element={<MovieDetailsPage/>}/>
          <Route path="*" element={<NotFound/>} />
        </Route>
      </Routes>
      <ErrorBoundary><AudioPlayer/></ErrorBoundary>
      <Toaster/>
      <RatingPrompt/>
    </BrowserRouter>
  )
}

export default App
