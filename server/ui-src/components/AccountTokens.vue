<script>
import AjaxLoader from "./AjaxLoader.vue";
import CommonMixins from "../mixins/CommonMixins";
import dayjs from "dayjs";

export default {
	components: {
		AjaxLoader,
	},

	mixins: [CommonMixins],

	data() {
		return {
			tokens: [],
			name: "",
			role: "readonly",
			expiresInDays: 90,
			newToken: "", // only ever available straight after it is created
			revoking: false, // ID of the token awaiting confirmation
		};
	},

	mounted() {
		this.$refs.modal.addEventListener("show.bs.modal", this.loadTokens);
		this.$refs.modal.addEventListener("hidden.bs.modal", this.reset);
	},

	unmounted() {
		this.reset();
	},

	methods: {
		loadTokens() {
			this.get(this.resolve("/api/v1/tokens"), false, (response) => {
				this.tokens = response.data;
			});
		},

		createToken() {
			const data = { Name: this.name, Role: this.role, ExpiresInDays: this.expiresInDays };
			this.post(this.resolve("/api/v1/tokens"), data, (response) => {
				this.newToken = response.data.Token;
				this.name = "";
				this.loadTokens();
			});
		},

		revokeToken(id) {
			this.delete(this.resolve("/api/v1/tokens/" + id), null, () => {
				this.revoking = false;
				this.loadTokens();
			});
		},

		reset() {
			this.newToken = "";
			this.revoking = false;
		},

		date(d) {
			return d ? dayjs(d).format("D MMM YYYY") : "never";
		},

		isExpired(token) {
			return token.Expires !== null && dayjs(token.Expires).isBefore(dayjs());
		},
	},
};
</script>

<template>
	<div
		id="TokensModal"
		ref="modal"
		class="modal fade"
		tabindex="-1"
		aria-labelledby="TokensModalLabel"
		aria-hidden="true"
	>
		<div class="modal-dialog modal-xl">
			<div class="modal-content">
				<div class="modal-header">
					<h5 id="TokensModalLabel" class="modal-title">API access tokens</h5>
					<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>
				</div>
				<div class="modal-body">
					<p class="text-muted small">
						Programs use the API with the header <code>Authorization: Bearer &lt;token&gt;</code>.
					</p>

					<div v-if="newToken" class="alert alert-success" data-testid="new-token">
						<div class="mb-2">Copy this token now, it cannot be shown again.</div>
						<code class="d-block text-break user-select-all">{{ newToken }}</code>
						<button
							v-if="copyToClipboardSupported"
							type="button"
							class="btn btn-sm btn-outline-secondary mt-2"
							@click="copyToClipboard(newToken)"
						>
							<i class="bi bi-clipboard me-1"></i>
							{{ copiedText[newToken] ? "Copied" : "Copy" }}
						</button>
					</div>

					<form class="row g-2 align-items-end mb-4" @submit.prevent="createToken">
						<div class="col-md">
							<label for="tokenName" class="form-label small">Name</label>
							<input
								id="tokenName"
								v-model.trim="name"
								type="text"
								class="form-control"
								maxlength="100"
								required
							/>
						</div>
						<div class="col-md-3">
							<label for="tokenRole" class="form-label small">Access</label>
							<select id="tokenRole" v-model="role" class="form-select">
								<option value="readonly">Read-only</option>
								<option value="admin">Admin (send, change & delete)</option>
							</select>
						</div>
						<div class="col-md-2">
							<label for="tokenExpiry" class="form-label small">Expires</label>
							<select id="tokenExpiry" v-model.number="expiresInDays" class="form-select">
								<option :value="30">30 days</option>
								<option :value="90">90 days</option>
								<option :value="365">1 year</option>
								<option :value="0">Never</option>
							</select>
						</div>
						<div class="col-md-auto">
							<button type="submit" class="btn btn-success w-100">Create token</button>
						</div>
					</form>

					<div v-if="tokens.length" class="table-responsive">
						<table class="table table-sm align-middle small">
							<thead>
								<tr>
									<th>Name</th>
									<th>Access</th>
									<th>Created by</th>
									<th>Created</th>
									<th>Expires</th>
									<th>Last used</th>
									<th></th>
								</tr>
							</thead>
							<tbody>
								<tr v-for="token in tokens" :key="token.ID">
									<td class="text-break">{{ token.Name }}</td>
									<td>{{ token.Role === "admin" ? "Admin" : "Read-only" }}</td>
									<td>{{ token.CreatedBy }}</td>
									<td>{{ date(token.Created) }}</td>
									<td :class="isExpired(token) ? 'text-danger' : ''">{{ date(token.Expires) }}</td>
									<td>{{ date(token.LastUsed) }}</td>
									<td class="text-end text-nowrap">
										<template v-if="revoking === token.ID">
											<button class="btn btn-sm btn-danger me-1" @click="revokeToken(token.ID)">
												Confirm
											</button>
											<button class="btn btn-sm btn-outline-secondary" @click="revoking = false">
												Cancel
											</button>
										</template>
										<button
											v-else
											class="btn btn-sm btn-outline-danger"
											@click="revoking = token.ID"
										>
											Revoke
										</button>
									</td>
								</tr>
							</tbody>
						</table>
					</div>
					<p v-else class="text-muted">No access tokens.</p>
				</div>
				<div class="modal-footer">
					<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">Close</button>
				</div>
			</div>
		</div>
	</div>

	<AjaxLoader :loading="loading" />
</template>
