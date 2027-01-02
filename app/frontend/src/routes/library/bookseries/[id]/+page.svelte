<script lang="ts">
	import { page } from '$app/state';
	import { BookSetPage } from '#lib/discover/index.ts';
</script>

{#key page.params.id}<BookSetPage what="bookseries" id={page.params.id ?? ''} />{/key}
