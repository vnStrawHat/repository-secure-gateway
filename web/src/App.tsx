import { lazy, type ComponentType } from "react";
import { Navigate, Route, Routes } from "react-router";
import { RequireAuth, SessionProvider, useSession } from "@/auth/session";
import { SignInPage } from "@/auth/SignInPage";
import { landingPath } from "@/features/overview/model";
import { Shell } from "@/layout/Shell";

/** A page loaded on first visit: one chunk per page (Shell holds the Suspense). */
function page<K extends string>(load: () => Promise<Record<K, ComponentType>>, name: K) {
  return lazy(() => load().then((m) => ({ default: m[name] })));
}

const ListPage = page(() => import("@/features/repositories/ListPage"), "ListPage");
const ComponentPage = page(() => import("@/features/components/ComponentPage"), "ComponentPage");
const TokensPage = page(() => import("@/features/tokens/TokensPage"), "TokensPage");
const IntelPage = page(() => import("@/features/intel/IntelPage"), "IntelPage");
const RulesPage = page(() => import("@/features/policy/RulesPage"), "RulesPage");
const ExceptionsPage = page(() => import("@/features/policy/ExceptionsPage"), "ExceptionsPage");
const OverviewPage = page(() => import("@/features/overview/OverviewPage"), "OverviewPage");
const RiskPage = page(() => import("@/features/risk/RiskPage"), "RiskPage");
const MalwarePage = page(() => import("@/features/malware/MalwarePage"), "MalwarePage");
const AccessPage = page(() => import("@/features/access/AccessPage"), "AccessPage");
const SettingsPage = page(() => import("@/features/settings/SettingsPage"), "SettingsPage");
const TasksPage = page(() => import("@/features/tasks/TasksPage"), "TasksPage");
const AuditPage = page(() => import("@/features/audit/AuditPage"), "AuditPage");
const BlobStoresPage = page(() => import("@/features/blobstores/BlobStoresPage"), "BlobStoresPage");
const CleanupPage = page(() => import("@/features/cleanup/CleanupPage"), "CleanupPage");
const ApiReferencePage = page(() => import("@/features/apiref/ApiReferencePage"), "ApiReferencePage");
const SearchPage = page(() => import("@/features/search/SearchPage"), "SearchPage");
const BrowsePage = page(() => import("@/features/browse/BrowsePage"), "BrowsePage");

/** Unknown paths (and "/", the default after sign-in) go to the user's landing page. */
function Landing() {
  const { can } = useSession();
  return <Navigate to={landingPath(can)} replace />;
}

export function App() {
  return (
    <SessionProvider>
      <Routes>
        <Route path="/sign-in" element={<SignInPage />} />
        <Route
          element={
            <RequireAuth>
              <Shell />
            </RequireAuth>
          }
        >
          <Route path="/overview" element={<OverviewPage />} />
          <Route path="/repositories" element={<ListPage />} />
          <Route path="/repositories/:name/components" element={<ComponentPage />} />
          <Route path="/tokens" element={<TokensPage />} />
          <Route path="/intel" element={<IntelPage />} />
          <Route path="/policy/rules" element={<RulesPage />} />
          <Route path="/policy/exceptions" element={<ExceptionsPage />} />
          <Route path="/risk" element={<RiskPage />} />
          <Route path="/malware" element={<MalwarePage />} />
          <Route path="/access" element={<AccessPage />} />
          <Route path="/settings" element={<SettingsPage />} />
          <Route path="/tasks" element={<TasksPage />} />
          <Route path="/audit" element={<AuditPage />} />
          <Route path="/blob-stores" element={<BlobStoresPage />} />
          <Route path="/cleanup" element={<CleanupPage />} />
          <Route path="/api-reference" element={<ApiReferencePage />} />
          <Route path="/search" element={<SearchPage />} />
          <Route path="/browse" element={<BrowsePage />} />
          <Route path="/browse/:repo" element={<BrowsePage />} />
          <Route path="*" element={<Landing />} />
        </Route>
      </Routes>
    </SessionProvider>
  );
}
