// Shows the sentence for a failure code; "Upload failed." is the catch-all.
export default function ErrorMessage({ code, fallback = 'Upload failed.' }: { code: string; fallback?: string }) {
  switch (code) {
    case 'storage_full':
      return <span role="alert">Your Google Drive is full. Free up space and try again.</span>
    case 'storage_limit':
      return <span role="alert">There's no room left in your Palla storage. Delete photos you don't need and try again.</span>
    case 'server_full':
      return <span role="alert">Palla's server is out of space for new photos. Try again later.</span>
    case 'reconnect_required':
      return (
        <span role="alert">
          Palla lost access to your Google Drive. <a href="/auth/google">Reconnect Google</a>
        </span>
      )
    case 'unsupported_type':
      return <span role="alert">Only JPEG and PNG photos are supported.</span>
    case 'too_large':
      return <span role="alert">This file is too large.</span>
    case 'unauthenticated':
      return (
        <span role="alert">
          Your session has expired. <a href="/auth/google">Sign in again</a>
        </span>
      )
    case 'invalid_request':
      return <span role="alert">Check the values and try again.</span>
    default:
      return <span role="alert">{fallback}</span>
  }
}
