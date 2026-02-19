.PHONY: build init plan apply destroy clean help

# Default target
help:
	@echo "Available targets:"
	@echo "  make build   - Build Lambda function"
	@echo "  make init    - Initialize Terraform"
	@echo "  make plan    - Run Terraform plan"
	@echo "  make apply   - Build and deploy infrastructure"
	@echo "  make destroy - Destroy infrastructure"
	@echo "  make clean   - Remove build artifacts"
	@echo "  make test    - Upload test manifest to trigger pipeline"

# Build Lambda function
build:
	@echo "Building Lambda functions..."
	@echo "Building store-token Lambda..."
	cd lambdas/store-token && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "Building textract-callback Lambda..."
	cd lambdas/textract-callback && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "Building textract-results Lambda..."
	cd lambdas/textract-results && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "Building prepare-bedrock-batch Lambda..."
	cd lambdas/prepare-bedrock-batch && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "Building bedrock-callback Lambda..."
	cd lambdas/bedrock-callback && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "Building bedrock-extractor Lambda..."
	cd lambdas/bedrock-extractor && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "Building enrich-documents Lambda..."
	cd lambdas/enrich-documents && \
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap main.go && \
	zip -j lambda.zip bootstrap
	@echo "All Lambdas built successfully!"

# Initialize Terraform
init:
	@echo "Initializing Terraform..."
	terraform init

# Run Terraform plan
plan: build
	@echo "Running Terraform plan..."
	terraform plan

# Deploy infrastructure
apply: build
	@echo "Deploying infrastructure..."
	terraform apply

# Auto-approve apply (use with caution)
deploy: build
	@echo "Deploying infrastructure (auto-approved)..."
	terraform apply -auto-approve

# Destroy infrastructure
destroy:
	@echo "Destroying infrastructure..."
	terraform destroy

# Clean build artifacts
clean:
	@echo "Cleaning build artifacts..."
	rm -f lambdas/hello-world/bootstrap
	rm -f lambdas/hello-world/lambda.zip
	rm -f lambdas/store-token/bootstrap
	rm -f lambdas/store-token/lambda.zip
	rm -f lambdas/textract-callback/bootstrap
	rm -f lambdas/textract-callback/lambda.zip
	rm -f lambdas/textract-results/bootstrap
	rm -f lambdas/textract-results/lambda.zip
	rm -f lambdas/enrich-documents/bootstrap
	rm -f lambdas/enrich-documents/lambda.zip
	@echo "Clean complete!"

# Test the pipeline by uploading a manifest
test:
	@echo "Uploading test manifest..."
	@BUCKET=$$(terraform output -raw manifest_bucket_name 2>/dev/null) && \
	if [ -z "$$BUCKET" ]; then \
		echo "Error: Run 'make apply' first to create infrastructure"; \
		exit 1; \
	fi && \
	echo '{"test": "data", "timestamp": "'$$(date -u +%Y-%m-%dT%H:%M:%SZ)'"}' > test-manifest.json && \
	aws s3 cp test-manifest.json s3://$$BUCKET/ && \
	echo "Test manifest uploaded to s3://$$BUCKET/test-manifest.json" && \
	rm test-manifest.json

# Show outputs
outputs:
	@terraform output
