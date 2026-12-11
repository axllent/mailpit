<script>
import AccountTokens from "./AccountTokens.vue";
import AjaxLoader from "./AjaxLoader.vue";
import Settings from "./AppSettings.vue";
import CommonMixins from "../mixins/CommonMixins";
import { mailbox } from "../stores/mailbox";

export default {
	components: {
		AccountTokens,
		AjaxLoader,
		Settings,
	},

	mixins: [CommonMixins],

	props: {
		modals: {
			type: Boolean,
			default: false,
		},
	},

	data() {
		return {
			mailbox,
			licenses: [],
		};
	},

	computed: {
		isEdgeBuild() {
			const re = /^(v\d+.\d+.\d+-)/i;
			return re.test(mailbox.appInfo.Version);
		},
	},

	methods: {
		loadInfo() {
			this.get(this.resolve("/api/v1/info"), false, (response) => {
				mailbox.appInfo = response.data;
				this.modal("AppInfoModal").show();
			});
		},

		signOut() {
			this.post(this.resolve("/logout"), null, () => {
				window.location.assign(this.resolve("/login"));
			});
		},

		loadLicenses() {
			if (this.licenses.length) {
				return;
			}
			this.get(this.resolve("/api/licenses"), false, (response) => {
				this.licenses = response.data;
			});
		},

		requestNotifications() {
			// check if the browser supports notifications
			if (!("Notification" in window)) {
				alert("This browser does not support desktop notifications");
			}

			// we need to ask the user for permission
			else if (Notification.permission !== "denied") {
				Notification.requestPermission().then((permission) => {
					if (permission === "granted") {
						mailbox.notificationsEnabled = true;
					}

					this.modal("EnableNotificationsModal").hide();
				});
			}
		},
	},
};
</script>

<template>
	<template v-if="!modals">
		<div class="bg-body ms-sm-n1 me-sm-n1 py-2 text-muted small about-mailpit">
			<div v-if="mailbox.uiConfig.Account?.Enabled" class="d-flex align-items-center gap-1 mb-2 ps-2">
				<span
					class="text-truncate me-auto"
					:title="mailbox.uiConfig.Account.DisplayName || mailbox.uiConfig.Account.Username"
					data-testid="account-name"
				>
					<i class="bi bi-person-fill me-1"></i>
					{{ mailbox.uiConfig.Account.Username }}
					<span v-if="mailbox.readOnly" class="badge text-bg-secondary ms-1">read-only</span>
				</span>
				<button
					v-if="!mailbox.readOnly"
					class="btn btn-sm btn-outline-secondary"
					data-bs-toggle="modal"
					data-bs-target="#TokensModal"
					title="API access tokens"
				>
					<i class="bi bi-key-fill"></i>
				</button>
				<button class="btn btn-sm btn-outline-secondary" title="Sign out" @click="signOut()">
					<i class="bi bi-box-arrow-right"></i>
				</button>
			</div>

			<button class="text-muted btn btn-sm" @click="loadInfo()">
				<i class="bi bi-info-circle-fill me-1"></i>
				About
			</button>

			<button
				class="btn btn-sm btn-outline-secondary float-end"
				data-bs-toggle="modal"
				data-bs-target="#SettingsModal"
				title="Mailpit UI settings"
			>
				<i class="bi bi-gear-fill"></i>
			</button>

			<button
				v-if="mailbox.connected && mailbox.notificationsSupported && !mailbox.notificationsEnabled"
				class="btn btn-sm btn-outline-secondary float-end me-2"
				data-bs-toggle="modal"
				data-bs-target="#EnableNotificationsModal"
				title="Enable browser notifications"
			>
				<i class="bi bi-bell"></i>
			</button>
		</div>
	</template>

	<template v-else>
		<!-- Modals -->
		<div
			id="AppInfoModal"
			class="modal modal-xl fade"
			tabindex="-1"
			aria-labelledby="AppInfoModalLabel"
			aria-hidden="true"
		>
			<div class="modal-dialog">
				<div v-if="mailbox.appInfo.RuntimeStats" class="modal-content">
					<div class="modal-header">
						<h5 id="AppInfoModalLabel" class="modal-title">
							Mailpit
							<code>({{ mailbox.appInfo.Version }})</code>
							<span v-if="isEdgeBuild" class="badge bg-info text-dark ms-2">edge build</span>
						</h5>
						<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>
					</div>
					<div class="modal-body">
						<ul class="nav nav-tabs" role="tablist">
							<li class="nav-item" role="presentation">
								<button
									id="about-tab"
									class="nav-link active"
									data-bs-toggle="tab"
									data-bs-target="#about-tab-pane"
									type="button"
									role="tab"
									aria-controls="about-tab-pane"
									aria-selected="true"
								>
									About
								</button>
							</li>
							<li class="nav-item" role="presentation">
								<button
									id="licenses-tab"
									class="nav-link"
									data-bs-toggle="tab"
									data-bs-target="#licenses-tab-pane"
									type="button"
									role="tab"
									aria-controls="licenses-tab-pane"
									aria-selected="false"
									@click="loadLicenses"
								>
									License information
								</button>
							</li>
						</ul>

						<div class="tab-content mt-3">
							<div
								id="about-tab-pane"
								class="tab-pane fade show active"
								role="tabpanel"
								aria-labelledby="about-tab"
							>
								<div class="row g-3">
									<div class="col-xl-6">
										<div v-if="mailbox.appInfo.LatestVersion != 'disabled'">
											<div v-if="mailbox.appInfo.LatestVersion == ''" class="row g-3">
												<div class="col">
													<div class="alert alert-warning mb-3">
														There might be a newer version available. The check failed.
													</div>
												</div>
											</div>
											<div
												v-else-if="mailbox.appInfo.Version != mailbox.appInfo.LatestVersion"
												class="row g-3"
											>
												<div class="col">
													<a
														class="btn btn-warning d-block mb-3"
														:href="
															'https://github.com/axllent/mailpit/releases/tag/' +
															mailbox.appInfo.LatestVersion
														"
													>
														<template
															v-if="isEdgeBuild || mailbox.appInfo.Version == 'dev'"
														>
															Latest stable Mailpit ({{ mailbox.appInfo.LatestVersion }})
															release
														</template>
														<template v-else>
															A new version of Mailpit ({{
																mailbox.appInfo.LatestVersion
															}}) is available
														</template>
													</a>
												</div>
											</div>
										</div>
										<div class="row g-3">
											<div class="col-12">
												<RouterLink to="/api/v1/" class="btn btn-primary w-100" target="_blank">
													<i class="bi bi-braces"></i>
													OpenAPI documentation
												</RouterLink>
											</div>
											<div class="col-sm-6">
												<a
													class="btn btn-primary w-100"
													href="https://github.com/axllent/mailpit"
													target="_blank"
												>
													<i class="bi bi-github"></i>
													Github
												</a>
											</div>
											<div class="col-sm-6">
												<a
													class="btn btn-primary w-100"
													href="https://mailpit.axllent.org/docs/"
													target="_blank"
												>
													Documentation
												</a>
											</div>
											<div class="col-6">
												<div class="card border-secondary text-center">
													<div class="card-header">Database size</div>
													<div class="card-body text-muted">
														<h5 class="card-title">
															{{ getFileSize(mailbox.appInfo.DatabaseSize) }}
														</h5>
													</div>
												</div>
											</div>
											<div class="col-6">
												<div class="card border-secondary text-center">
													<div class="card-header">RAM usage</div>
													<div class="card-body text-muted">
														<h5 class="card-title">
															{{ getFileSize(mailbox.appInfo.RuntimeStats.Memory) }}
														</h5>
													</div>
												</div>
											</div>
										</div>
									</div>
									<div class="col-xl-6">
										<div class="card border-secondary h-100">
											<div class="card-header h4">
												Runtime statistics
												<button
													class="btn btn-sm btn-outline-secondary float-end"
													@click="loadInfo()"
												>
													Refresh
												</button>
											</div>
											<div class="card-body text-muted">
												<table class="table table-sm table-borderless mb-0">
													<tbody>
														<tr>
															<td>Mailpit up since</td>
															<td>
																{{
																	secondsToRelative(
																		mailbox.appInfo.RuntimeStats.Uptime,
																	)
																}}
															</td>
														</tr>
														<tr>
															<td>Messages deleted</td>
															<td>
																{{
																	formatNumber(
																		mailbox.appInfo.RuntimeStats.MessagesDeleted,
																	)
																}}
															</td>
														</tr>
														<tr>
															<td>SMTP messages accepted</td>
															<td>
																{{
																	formatNumber(
																		mailbox.appInfo.RuntimeStats.SMTPAccepted,
																	)
																}}
																<small class="text-muted">
																	({{
																		getFileSize(
																			mailbox.appInfo.RuntimeStats
																				.SMTPAcceptedSize,
																		)
																	}})
																</small>
															</td>
														</tr>
														<tr>
															<td>SMTP messages rejected</td>
															<td>
																{{
																	formatNumber(
																		mailbox.appInfo.RuntimeStats.SMTPRejected,
																	)
																}}
															</td>
														</tr>
														<tr v-if="mailbox.uiConfig.DuplicatesIgnored">
															<td>SMTP messages ignored</td>
															<td>
																{{
																	formatNumber(
																		mailbox.appInfo.RuntimeStats.SMTPIgnored,
																	)
																}}
															</td>
														</tr>
													</tbody>
												</table>
											</div>
										</div>
									</div>
								</div>
							</div>

							<div
								id="licenses-tab-pane"
								class="tab-pane fade"
								role="tabpanel"
								aria-labelledby="licenses-tab"
							>
								<div v-if="!licenses.length" class="text-muted">Loading license information...</div>
								<div v-else id="licensesAccordion" class="accordion">
									<div v-for="(entry, index) in licenses" :key="entry.Name" class="accordion-item">
										<h2 class="accordion-header">
											<button
												:class="['accordion-button', { collapsed: index > 0 }]"
												type="button"
												data-bs-toggle="collapse"
												:data-bs-target="'#license-' + index"
												:aria-controls="'license-' + index"
											>
												{{ entry.Name }}
												<span
													:class="['badge ms-2', index === 0 ? 'bg-primary' : 'bg-secondary']"
													>{{ entry.License }}</span
												>
											</button>
										</h2>
										<div
											:id="'license-' + index"
											:class="['accordion-collapse collapse', { show: index === 0 }]"
											data-bs-parent="#licensesAccordion"
										>
											<div class="accordion-body">
												<pre class="mb-0" style="white-space: pre-wrap">{{ entry.Text }}</pre>
											</div>
										</div>
									</div>
								</div>
							</div>
						</div>
					</div>
					<div class="modal-footer">
						<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">Close</button>
					</div>
				</div>
			</div>
		</div>

		<div
			id="EnableNotificationsModal"
			class="modal fade"
			tabindex="-1"
			aria-labelledby="EnableNotificationsModalLabel"
			aria-hidden="true"
		>
			<div class="modal-dialog modal-lg">
				<div class="modal-content">
					<div class="modal-header">
						<h5 id="EnableNotificationsModalLabel" class="modal-title">Enable browser notifications?</h5>
						<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>
					</div>
					<div class="modal-body">
						<p class="h4">Get browser notifications when Mailpit receives new messages?</p>
						<p>
							Note that your browser will ask you for confirmation when you click
							<code>enable notifications</code>, and that you must have Mailpit open in a browser tab to
							be able to receive the notifications.
						</p>
						<p>Click a notification to return to the Mailpit tab and open that message.</p>
					</div>
					<div class="modal-footer">
						<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">Cancel</button>
						<button type="button" class="btn btn-success" @click="requestNotifications">
							Enable notifications
						</button>
					</div>
				</div>
			</div>
		</div>

		<Settings />
		<AccountTokens v-if="mailbox.uiConfig.Account?.Enabled && !mailbox.readOnly" />
	</template>

	<AjaxLoader :loading="loading" />
</template>
