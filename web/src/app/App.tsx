import { Suspense } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { Empty, Loading, ToastProvider } from '@/components/ui'
import { Account } from './Account'
import { AuthProvider, useAuth } from './auth'
import { Layout, useTheme } from './Layout'
import { Login, MFA } from './Login'
import { allRoutes } from './registry'

function Forbidden() {
  return <Empty title="Accès refusé">Votre rôle ne donne pas accès à cette page.</Empty>
}

function NotFound() {
  return <Empty title="Page introuvable">Cette adresse ne correspond à aucun écran de la console.</Empty>
}

function Gate() {
  const { state, can } = useAuth()
  useTheme()
  if (state.status === 'loading') return <Loading label="Connexion…" />
  if (state.status === 'anonymous') return <Login />
  if (state.status === 'mfa') return <MFA />
  if (state.mfaSetupRequired) {
    return (
      <Layout>
        <Account forced />
      </Layout>
    )
  }
  return (
    <Layout>
      <Suspense fallback={<Loading />}>
        <Routes>
          {allRoutes.map((r) => {
            const C = r.component
            return <Route key={r.path} path={`/${r.path}`} element={can(r.perm) ? <C /> : <Forbidden />} />
          })}
          <Route path="/account" element={<Account />} />
          <Route path="/login" element={<Navigate to="/" replace />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </Suspense>
    </Layout>
  )
}

export function App() {
  return (
    <BrowserRouter>
      <ToastProvider>
        <AuthProvider>
          <Gate />
        </AuthProvider>
      </ToastProvider>
    </BrowserRouter>
  )
}
