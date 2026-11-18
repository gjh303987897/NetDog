# WebDAV, SMB, and S3 storage connections

Open **Storage** in the sidebar on Windows, macOS, and Linux. On Android, iPhone,
and iPad, open **Hosts**, then tap **Storage**. Choose **Add WebDAV**, **Add SMB**,
or **Add S3**, save the connection, then select **Connect**.

- For WebDAV, enter the HTTPS URL of the collection and the username and password
  it accepts. Leave the credentials blank for a collection with anonymous access.
- For SMB, enter the host or IP address and the share name in separate fields.
  Port 445 is the default. Enter the server account's username and password, and
  the optional domain separately. Netcatty uses SMB 2/3 with message signing and
  NTLMv2 authentication. On iPhone or iPad, allow local network access when
  connecting to a share on your LAN.
- For S3, enter the bucket name, access key ID, and secret access key. Add the
  session token when using temporary credentials. Choose a provider to fill in
  its request defaults:

  | Provider | Required connection details |
  | --- | --- |
  | Amazon S3 or compatible | Enter the region. Leave the endpoint blank for AWS, or enter an HTTPS endpoint for another S3-compatible service. Enable path-style addressing when the server expects `/bucket/object` URLs. |
  | MinIO | Enter the server's HTTPS endpoint. Path-style addressing is on by default. Use the server's configured region if it differs from `us-east-1`. |
  | Cloudflare R2 | Enter your Cloudflare account ID or the full R2 S3 API endpoint. Netcatty sets the signing region to `auto`. |
  | Alibaba Cloud OSS | Enter the bucket's region, such as `cn-hangzhou`. Leave the endpoint blank for the regional OSS endpoint, or enter a bucket-bound HTTPS custom domain when required by OSS. |
  | Tencent Cloud COS | Enter the bucket's region, such as `ap-guangzhou`, and include the APPID suffix in the bucket name, such as `examplebucket-1250000000`. |

Connections are stored apart from the syncable vault, and credentials are
encrypted on the device. **Edit** updates a saved connection. **Delete** removes
the profile from this device.

Open a folder or S3 prefix to browse its contents. Select a file for the built-in
preview when previews are enabled. **Upload** opens the system file picker, and
**Download** uses the desktop folder picker or the mobile system save dialog.
Uploads request creation only and report a conflict for an existing name. SMB
uploads use a temporary file in the destination directory, so the account must
also have permission to rename and remove that file. S3 uses a single request per
upload, with a 5 GB application limit. OSS and COS also require permission to
read bucket versioning status and only allow uploads to buckets where versioning
has never been enabled. Listing, previewing, and downloading work independently
of that upload check.
