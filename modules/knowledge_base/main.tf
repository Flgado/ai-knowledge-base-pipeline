# Knowledge Base Module - S3 buckets and storage resources

resource "aws_s3_bucket" "manifest_bucket" {
  bucket = "manifest-bucket-${var.account_id}-${var.region}"

  tags = {
    Name        = "Manifest Bucket"
    Environment = var.environment
  }
}

# Enable EventBridge notifications on S3 bucket
resource "aws_s3_bucket_notification" "manifest_bucket_notifications" {
  bucket      = aws_s3_bucket.manifest_bucket.id
  eventbridge = true
}

# Bucket for Textract outputs
resource "aws_s3_bucket" "textract_output_bucket" {
  bucket = "textract-output-${var.account_id}-${var.region}"

  tags = {
    Name        = "Textract Output Bucket"
    Environment = var.environment
  }
}

# Bucket for Bedrock batch files and outputs
resource "aws_s3_bucket" "bedrock_batch_bucket" {
  bucket = "bedrock-batch-${var.account_id}-${var.region}"

  tags = {
    Name        = "Bedrock Batch Bucket"
    Environment = var.environment
  }
}

# ==============================================================
# IAM Role for Bedrock Knowledge Base
# ==============================================================

resource "aws_iam_role" "bedrock_kb_role" {
  name = "bedrock-kb-role-${var.account_id}-${var.region}"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect    = "Allow"
        Principal = { Service = "bedrock.amazonaws.com" }
        Action    = "sts:AssumeRole"
        Condition = {
          StringEquals = {
            "aws:SourceAccount" = var.account_id
          }
        }
      }
    ]
  })

  tags = {
    Name        = "Bedrock KB Role"
    Environment = var.environment
  }
}

resource "aws_iam_role_policy" "bedrock_kb_s3_policy" {
  name = "bedrock-kb-s3-policy"
  role = aws_iam_role.bedrock_kb_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "s3:GetObject",
          "s3:ListBucket"
        ]
        Resource = [
          aws_s3_bucket.manifest_bucket.arn,
          "${aws_s3_bucket.manifest_bucket.arn}/*"
        ]
      }
    ]
  })
}

resource "aws_iam_role_policy" "bedrock_kb_embed_policy" {
  name = "bedrock-kb-embed-policy"
  role = aws_iam_role.bedrock_kb_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["bedrock:InvokeModel"]
        Resource = ["arn:aws:bedrock:${var.region}::foundation-model/amazon.titan-embed-text-v2:0"]
      }
    ]
  })
}

resource "aws_iam_role_policy" "bedrock_kb_s3vectors_policy" {
  name = "bedrock-kb-s3vectors-policy"
  role = aws_iam_role.bedrock_kb_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "s3vectors:GetIndex",
          "s3vectors:PutVectors",
          "s3vectors:GetVectors",
          "s3vectors:DeleteVectors",
          "s3vectors:QueryVectors",
          "s3vectors:ListVectors"
        ]
        Resource = [
          aws_s3vectors_vector_bucket.kb_vectors.vector_bucket_arn,
          aws_s3vectors_index.kb_index.index_arn
        ]
      }
    ]
  })
}

# ==============================================================
# S3 Vectors resources for vector storage and indexing
# ==============================================================

resource "aws_s3vectors_vector_bucket" "kb_vectors" {
  vector_bucket_name = "kb-vectors-${var.account_id}-${var.region}"
}

resource "aws_s3vectors_index" "kb_index" {
  index_name         = "kb-index"
  vector_bucket_name = aws_s3vectors_vector_bucket.kb_vectors.vector_bucket_name

  data_type       = "float32"
  dimension       = 1024
  distance_metric = "cosine"
}

# ==============================================================
# Bedrock Knowledge Base
# ==============================================================

resource "aws_bedrockagent_knowledge_base" "main" {
  name        = "${var.project_name}-kb-${var.environment}"
  description = "Knowledge base for ${var.project_name} documents"
  role_arn    = aws_iam_role.bedrock_kb_role.arn

  knowledge_base_configuration {
    type = "VECTOR"
    vector_knowledge_base_configuration {
      embedding_model_arn = "arn:aws:bedrock:${var.region}::foundation-model/amazon.titan-embed-text-v2:0"
      embedding_model_configuration {
        bedrock_embedding_model_configuration {
          dimensions          = 1024
          embedding_data_type = "FLOAT32"
        }
      }
    }
  }

  storage_configuration {
    type = "S3_VECTORS"
    s3_vectors_configuration {
      index_arn = aws_s3vectors_index.kb_index.index_arn
    }
  }

  depends_on = [
    aws_iam_role_policy.bedrock_kb_s3_policy,
    aws_iam_role_policy.bedrock_kb_embed_policy,
    aws_iam_role_policy.bedrock_kb_s3vectors_policy,
  ]

  tags = {
    Name        = "${var.project_name}-kb"
    Environment = var.environment
  }
}

# ==============================================================
# Bedrock Data Source - scans manifest bucket for PDFs
# ==============================================================

resource "aws_bedrockagent_data_source" "manifest" {
  knowledge_base_id = aws_bedrockagent_knowledge_base.main.id
  name              = "${var.project_name}-docs"
  description       = "PDF documents from the manifest bucket"

  data_source_configuration {
    type = "S3"
    s3_configuration {
      bucket_arn         = aws_s3_bucket.manifest_bucket.arn
      inclusion_prefixes = ["docs/"]
    }
  }

  vector_ingestion_configuration {
    chunking_configuration {
      chunking_strategy = "FIXED_SIZE"
      fixed_size_chunking_configuration {
        max_tokens         = 200
        overlap_percentage = 10
      }
    }
  }
}
