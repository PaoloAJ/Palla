import type { ReactNode } from 'react'
import googleG from './google-g.png'

// The signed-out page: what signing in does, before Google asks for anything.
// Nothing is saved when Drive is left off, so that visitor is told what is
// missing and starts again. Any other failed sign-in is a message above the title.
export default function SignIn({ message, driveLeftOff }: { message: string | null; driveLeftOff: boolean }) {
  return (
    <div className="sign-in">
      <div className="sign-in-start">
        {driveLeftOff ? (
          <>
            <h1 className="page-title">Palla still needs Google Drive</h1>
            <p role="alert" className="sign-in-lead">
              You're not signed in yet. Google Drive was left off, and that's where your photos are kept.
            </p>
            <p>Try again, and when Google shows a box for Drive, tick it before you continue.</p>
            <GoogleButton />
          </>
        ) : (
          <>
            {message && <p role="alert">{message}</p>}
            <h1 className="page-title">Sign in or create your account</h1>
            <p className="sign-in-lead">
              Palla is for photographers. One button does both: if you're new, it makes your account.
            </p>
            <GoogleButton />
            <div className="sign-in-clients">
              <h2>Looking at photos someone sent you?</h2>
              <p className="muted">You don't need an account. Open the link your photographer gave you.</p>
            </div>
          </>
        )}
      </div>
      <section>
        {driveLeftOff ? (
          <h2>What you're allowing</h2>
        ) : (
          <>
            <h2 id="next">What happens next</h2>
            <ol className="sign-in-steps" aria-labelledby="next">
              <Step title="Choose your Google account">
                Palla gets your name and email address, never your Google password.
              </Step>
              <Step title="Allow Google Drive">
                Your full-size photos are kept in your own Drive, so Palla needs permission to put them there. If Google
                shows a box for Drive, tick it.
              </Step>
              <Step title="Make your first gallery">
                You'll be back here with a new folder called Palla in your Drive. Drag in photos and send your client the
                link.
              </Step>
            </ol>
          </>
        )}
        <div className="sign-in-access">
          <div>
            <h3 id="can">With your permission, Palla can</h3>
            <ul aria-labelledby="can">
              <li>Add the photos you upload to your Drive</li>
              <li>Open or delete only the files it added</li>
            </ul>
          </div>
          <div>
            <h3 id="cannot">Palla can't</h3>
            <ul aria-labelledby="cannot">
              <li>See anything else in your Drive</li>
              <li>Read your email</li>
            </ul>
          </div>
        </div>
        <p className="muted">
          You can delete your account whenever you like, and your photos stay in your Drive.{' '}
          <a href="/privacy">Privacy policy</a>
        </p>
      </section>
    </div>
  )
}

function Step({ title, children }: { title: string; children: ReactNode }) {
  return (
    <li>
      <div>
        <h3>{title}</h3>
        <p className="muted">{children}</p>
      </div>
    </li>
  )
}

// Google's rules for a button of your own: its G in color, one of its texts,
// and its colors for light and dark.
function GoogleButton() {
  return (
    <a className="google-button" href="/auth/google">
      <img src={googleG} alt="" width="20" height="20" />
      Continue with Google
    </a>
  )
}
