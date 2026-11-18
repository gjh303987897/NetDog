package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
)

func (a *App) storageView(c *ui.Context, mobile bool) {
	a.loadStorageConnections()
	workspace := &a.storage
	ui.Column(c.Key("storage-workspace")).Fill().MinWidth(0).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if mobile && ui.Button(c, a.T("Back")).Height(44).Clicked() {
				a.disconnectStorage()
				workspace.draft, workspace.formError, workspace.deleteID = nil, "", ""
				a.Section = SectionHosts
			}
			ui.Text(c, a.T("Storage")).Bold().FontSize(20).Grow(1).MinWidth(0)
			if workspace.pane != nil && ui.Button(c, a.T("Disconnect")).Height(44).Clicked() {
				a.disconnectStorage()
			}
		})
		ui.Divider(c)
		switch {
		case workspace.pane != nil:
			a.storageFilesView(c, workspace.pane)
		case workspace.draft != nil:
			a.storageEditor(c)
		default:
			a.storageConnectionsView(c)
		}
	})
}

func (a *App) storageConnectionsView(c *ui.Context) {
	workspace := &a.storage
	if workspace.loadError != nil {
		ui.Text(c, a.T("Could not load storage connections: %s", workspace.loadError)).Padding(12).TextColor(c.Theme().Danger)
		return
	}
	ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Padding(12).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if ui.Button(c, a.T("Add WebDAV")).Grow(1).MinWidth(0).Height(44).Clicked() {
					workspace.draft = &domain.StorageConnection{Protocol: domain.StorageWebDAV}
					workspace.formError = ""
				}
				if ui.Button(c, a.T("Add SMB")).Grow(1).MinWidth(0).Height(44).Clicked() {
					workspace.draft = &domain.StorageConnection{Protocol: domain.StorageSMB, SMBPort: "445"}
					workspace.formError = ""
				}
				if ui.Button(c, a.T("Add S3")).Grow(1).MinWidth(0).Height(44).Clicked() {
					workspace.draft = &domain.StorageConnection{Protocol: domain.StorageS3, Region: "us-east-1"}
					workspace.formError = ""
				}
			})
			if workspace.formError != "" {
				ui.Text(c, workspace.formError).TextColor(c.Theme().Danger)
			}
			if len(workspace.connections) == 0 {
				ui.Text(c, a.T("No storage connections saved.")).TextColor(c.Theme().TextMuted)
			}
			for _, connection := range workspace.connections {
				ui.Column(c.Key(connection.ID)).FillWidth().MinWidth(0).Gap(6).Padding(10).Radius(8).Background(c.Theme().Surface).Children(func() {
					ui.Text(c, connection.Label).SingleLine().Bold()
					protocol, location := "WebDAV", connection.Endpoint
					switch connection.Protocol {
					case domain.StorageSMB:
						protocol, location = "SMB", connection.SMBHost+"/"+connection.SMBShare
					case domain.StorageS3:
						target, _ := connection.ResolveS3Endpoint()
						protocol, location = a.s3ProviderLabel(connection.S3Provider), connection.Bucket+" · "+target.Region
					}
					ui.Text(c, protocol+" · "+location).SingleLine().TextColor(c.Theme().TextMuted)
					ui.Row(c).Gap(6).Children(func() {
						if workspace.deleteID == connection.ID {
							if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
								workspace.deleteID = ""
							}
							if ui.Button(c, a.T("Confirm deletion")).Height(44).Clicked() {
								updated := slices.DeleteFunc(slices.Clone(workspace.connections), func(saved domain.StorageConnection) bool { return saved.ID == connection.ID })
								if a.saveStorageConnections(updated) {
									workspace.deleteID = ""
								}
							}
							return
						}
						if ui.PrimaryButton(c, a.T("Connect")).Height(44).Clicked() {
							a.connectStorage(connection)
						}
						if ui.Button(c, a.T("Edit")).Height(44).Clicked() {
							workspace.draft, workspace.formError, workspace.deleteID = &connection, "", ""
						}
						if ui.Button(c, a.T("Delete")).Height(44).Clicked() {
							workspace.deleteID = connection.ID
						}
					})
				})
			}
		})
	})
}

func (a *App) storageEditor(c *ui.Context) {
	workspace, draft := &a.storage, a.storage.draft
	ui.Scroll(c.Key("storage-editor")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(640).Padding(12).Gap(8).Children(func() {
			field := func(value *string, label, placeholder string, secret bool) {
				ui.Column(c.Key(label)).FillWidth().Gap(4).Children(func() {
					ui.Text(c, a.T(label)).FontSize(12)
					input := ui.TextInput(c, value).Label(a.T(label)).Placeholder(placeholder).FillWidth().Height(44)
					if secret {
						input.Password()
					}
				})
			}
			protocol := "WebDAV"
			switch draft.Protocol {
			case domain.StorageSMB:
				protocol = "SMB"
			case domain.StorageS3:
				protocol = "S3"
			}
			ui.Text(c, protocol).Bold()
			field(&draft.Label, "Name", "", false)
			switch draft.Protocol {
			case domain.StorageWebDAV:
				field(&draft.Endpoint, "WebDAV URL", "https://example.com/webdav/", false)
				field(&draft.Username, "Username", "", false)
				field(&draft.Password, "Password", "", true)
			case domain.StorageSMB:
				field(&draft.SMBHost, "SMB server", "nas.local", false)
				field(&draft.SMBPort, "SMB port", "445", false)
				field(&draft.SMBShare, "Share name", "", false)
				field(&draft.SMBDomain, "SMB domain (optional)", "", false)
				field(&draft.Username, "Username", "", false)
				field(&draft.Password, "Password", "", true)
			case domain.StorageS3:
				a.s3ProviderSelect(c, draft)
				if draft.S3Provider == domain.S3R2 {
					field(&draft.R2AccountID, "Cloudflare account ID", "", false)
				}
				endpointLabel, endpointHint := "S3 custom endpoint (optional)", "https://s3.example.com"
				regionHint, bucketHint := "us-east-1", ""
				switch draft.S3Provider {
				case domain.S3MinIO:
					endpointLabel, endpointHint = "MinIO endpoint", "https://minio.example.com"
				case domain.S3R2:
					endpointHint = "https://<account-id>.r2.cloudflarestorage.com"
				case domain.S3OSS:
					endpointHint, regionHint = "https://oss-cn-hangzhou.aliyuncs.com", "cn-hangzhou"
				case domain.S3COS:
					endpointHint, regionHint, bucketHint = "https://cos.ap-guangzhou.myqcloud.com", "ap-guangzhou", "examplebucket-1250000000"
				}
				field(&draft.Endpoint, endpointLabel, endpointHint, false)
				field(&draft.Bucket, "Bucket", bucketHint, false)
				if draft.S3Provider != domain.S3R2 {
					field(&draft.Region, "Region", regionHint, false)
				}
				field(&draft.AccessKey, "Access key ID", "", false)
				field(&draft.SecretKey, "Secret access key", "", true)
				field(&draft.SessionToken, "Session token (optional)", "", true)
				if draft.S3Provider == domain.S3Generic || draft.S3Provider == domain.S3MinIO {
					ui.Checkbox(c, &draft.PathStyle, a.T("Use path-style addressing"))
				}
			}
			if workspace.formError != "" {
				ui.Text(c, workspace.formError).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
					workspace.draft, workspace.formError = nil, ""
				}
				if ui.PrimaryButton(c, a.T("Save")).Height(44).Clicked() && workspace.draft != nil {
					a.saveStorageDraft()
				}
			})
		})
	})
}

func (a *App) s3ProviderLabel(provider domain.S3Provider) string {
	switch provider {
	case domain.S3MinIO:
		return "MinIO"
	case domain.S3R2:
		return "Cloudflare R2"
	case domain.S3OSS:
		return a.T("Alibaba Cloud OSS")
	case domain.S3COS:
		return a.T("Tencent Cloud COS")
	default:
		return a.T("Amazon S3 or compatible")
	}
}

func (a *App) s3ProviderSelect(c *ui.Context, draft *domain.StorageConnection) {
	providers := []domain.S3Provider{domain.S3Generic, domain.S3MinIO, domain.S3R2, domain.S3OSS, domain.S3COS}
	labels := make([]string, len(providers))
	for i, provider := range providers {
		labels[i] = a.s3ProviderLabel(provider)
	}
	selected := a.s3ProviderLabel(draft.S3Provider)
	ui.Text(c, a.T("S3 provider")).FontSize(12)
	selector := ui.Select(c.Key("s3-provider"), &selected, labels).Label(a.T("S3 provider")).FillWidth().MinWidth(0).Height(44)
	if !selector.Changed() {
		return
	}
	i := slices.Index(labels, selected)
	if i < 0 || draft.S3Provider == providers[i] {
		return
	}
	draft.S3Provider = providers[i]
	// Provider settings and credentials belong to the original service.
	draft.Endpoint, draft.Region, draft.R2AccountID = "", "", ""
	draft.AccessKey, draft.SecretKey, draft.SessionToken = "", "", ""
	draft.PathStyle = draft.S3Provider == domain.S3MinIO
	a.storage.formError = ""
}

func (a *App) storageFilesView(c *ui.Context, pane *fileManagerPane) {
	workspace := &a.storage
	if a.Settings.FilePreviewDisabled && pane.previewOpen {
		pane.setPreviewOpen(false)
	}
	if pane.previewOpen {
		if ui.Button(c, a.T("Back to files")).Height(44).Margin(6, 12).Clicked() {
			pane.setPreviewOpen(false)
		}
		ui.Box(c).Grow(1).FillWidth().MinHeight(0).Children(func() { a.fileManagerPreviewView(c, pane) })
		return
	}
	state := pane.session.Snapshot()
	if state.Path != workspace.path {
		workspace.page, workspace.path = 0, state.Path
	}
	ui.Column(c).FillWidth().Padding(6, 12).Gap(4).Children(func() {
		ui.Text(c, state.Title+"  "+state.Path).SingleLine().Tooltip(state.Path).Bold()
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, a.T("Up")).Height(44).Disabled(state.Busy || state.Path == "" || state.Path == "/").Clicked() {
				pane.session.Act(filemanager.ParentDirectory, "")
			}
			if state.Path == "" && !state.Busy && state.Notice != "" {
				if ui.Button(c, a.T("Back to connections")).Height(44).Clicked() {
					a.disconnectStorage()
				}
			} else if ui.Button(c, a.T("Refresh")).Height(44).Disabled(state.Busy || state.Path == "").Clicked() {
				pane.session.Act(filemanager.ReloadDirectory, "")
			}
			if ui.Button(c, a.T("Upload")).Height(44).Disabled(state.Busy || state.Path == "").Clicked() {
				pane.session.Act(filemanager.UploadFiles, "")
			}
		})
		if state.Busy {
			ui.Spinner(c).Label(a.T("Working…"))
		}
		if state.Notice != "" {
			ui.Text(c, state.Notice).FontSize(12)
		}
	})
	const pageSize = 100
	lastPage := max(0, (len(state.Entries)-1)/pageSize)
	workspace.page = min(workspace.page, lastPage)
	page := workspace.page
	ui.Scroll(c.Key(state.Path).Key(page)).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Padding(6, 12).Gap(4).Children(func() {
			if !state.Busy && state.Path != "" && len(state.Entries) == 0 {
				ui.Text(c, a.T("This directory is empty")).TextColor(c.Theme().TextMuted)
			}
			for _, entry := range state.Entries[page*pageSize : min((page+1)*pageSize, len(state.Entries))] {
				ui.Row(c.Key(entry.Path)).FillWidth().Gap(8).Children(func() {
					folder := entry.Mode.IsDir()
					label := entry.Name
					if folder {
						label += "/"
					}
					if ui.Button(c, label).Label(label).Grow(1).MinWidth(0).Height(44).
						Disabled(state.Busy || !folder && a.Settings.FilePreviewDisabled).Clicked() {
						if folder {
							pane.session.Act(filemanager.OpenEntry, entry.Path)
						} else {
							pane.session.Act(filemanager.SelectEntry, entry.Path)
							pane.setPreviewOpen(true)
						}
					}
					if !folder && ui.Button(c, "↓").Label(a.T("Download")).Tooltip(a.T("Download")).Height(44).Disabled(state.Busy).Clicked() {
						pane.session.Act(filemanager.DownloadEntry, entry.Path)
					}
				})
			}
		})
	})
	if lastPage > 0 {
		ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "‹").Label(a.T("Previous page")).Height(44).Disabled(page == 0 || state.Busy).Clicked() {
				workspace.page--
			}
			ui.Text(c, a.T("Page %d of %d", page+1, lastPage+1)).Grow(1)
			if ui.Button(c, "›").Label(a.T("Next page")).Height(44).Disabled(page == lastPage || state.Busy).Clicked() {
				workspace.page++
			}
		})
	}
}
