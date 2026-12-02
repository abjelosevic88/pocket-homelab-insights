import React from 'react'
import ReactDOM from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import './styles/base.css'
import './styles/insights.css'
import './pocket-ui/app.css'
import './pocket-ui/settings.css'
import { AppProvider, useApp } from './lib/app-context'
import { Loading, ToastProvider } from './pocket-ui/ui'
import Layout from './components/Layout'
import { ErrorBoundary } from './pocket-ui/ErrorBoundary'
import Login from './pages/Login'
import Home from './pages/Home'
import CarCosts from './pages/CarCosts'
import Projects from './pages/Projects'
import CashFlow from './pages/CashFlow'
import Spending from './pages/Spending'
import Views from './pages/Views'
import AppView from './pages/AppView'
import Timeline from './pages/Timeline'
import Review from './pages/Review'
import Matches from './pages/Matches'
import Coverage from './pages/Coverage'
import Sources from './pages/Sources'
import Settings from './pages/Settings'
import AI from './pages/AI'
import AIView from './pages/AIView'
import Notebooks from './pages/Notebooks'
import Notebook from './pages/Notebook'
import Weekly from './pages/Weekly'
import Analyses from './pages/Analyses'
import Analysis from './pages/Analysis'
import Homelab from './pages/Homelab'
import TablesOutput from './pages/TablesOutput'
import FlowsOutput from './pages/FlowsOutput'
import Runway from './pages/Runway'
import Experiments from './pages/Experiments'
import Data from './pages/Data'

function Gate({ children }: { children: React.ReactNode }) {
  const { status, user } = useApp()
  const loc = useLocation()
  if (!status) return <div className="boot"><img src="/favicon.svg" alt="" /><Loading /></div>
  if (status.needs_setup) return <Navigate to="/setup" replace />
  if (!user) return <Navigate to="/login" replace state={{ from: loc.pathname + loc.search }} />
  return <>{children}</>
}

function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login mode="login" />} />
      <Route path="/setup" element={<Login mode="setup" />} />
      <Route path="/settings/:tab?" element={<Gate><ErrorBoundary where="settings"><Settings /></ErrorBoundary></Gate>} />
      <Route element={<Gate><ErrorBoundary where="insights"><Layout /></ErrorBoundary></Gate>}>
        <Route path="/" element={<Home />} />
        <Route path="/car-costs" element={<CarCosts />} />
        <Route path="/projects" element={<Projects />} />
        <Route path="/money" element={<CashFlow />} />
        <Route path="/cash-flow" element={<CashFlow />} />
        <Route path="/data" element={<Data />} />
        <Route path="/spending" element={<Spending />} />
        <Route path="/views" element={<Views />} />
        <Route path="/apps/:app" element={<AppView />} />
        <Route path="/timeline" element={<Timeline />} />
        <Route path="/review" element={<Review />} />
        <Route path="/matches" element={<Matches />} />
        <Route path="/coverage" element={<Coverage />} />
        <Route path="/sources" element={<Sources />} />
        <Route path="/ai" element={<AI />} />
        <Route path="/ai/view" element={<AIView />} />
        <Route path="/notebooks" element={<Notebooks />} />
        <Route path="/notebooks/:id" element={<Notebook />} />
        <Route path="/weekly" element={<Weekly />} />
        <Route path="/outputs/tables" element={<TablesOutput />} />
        <Route path="/outputs/flows" element={<FlowsOutput />} />
        <Route path="/analyses" element={<Analyses />} />
        <Route path="/analyses/runway" element={<Runway />} />
        <Route path="/analyses/experiments" element={<Experiments />} />
        <Route path="/analyses/:id" element={<Analysis />} />
        <Route path="/homelab" element={<Homelab />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <BrowserRouter>
      <ErrorBoundary where="app"><ToastProvider><AppProvider><App /></AppProvider></ToastProvider></ErrorBoundary>
    </BrowserRouter>
  </React.StrictMode>,
)
