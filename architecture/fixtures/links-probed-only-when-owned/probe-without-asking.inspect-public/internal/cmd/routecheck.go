package cmd

func (c *controller) lookAt(ctx context.Context, a string) bool {
	return c.public.InspectPublic(ctx, a).Page
}
