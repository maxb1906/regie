import { Link, useParams } from 'react-router-dom'
import { JobOutput } from '@/components/JobOutput'
import { Panel } from '@/components/ui'

export default function JobPage() {
  const { id } = useParams()
  return (
    <div className="page">
      <p className="small">
        <Link className="link" to="/jobs">
          Historique des actions
        </Link>
      </p>
      <Panel>
        <JobOutput jobId={id!} />
      </Panel>
    </div>
  )
}
